package goja_bindings

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"seanime/internal/security"
	"seanime/internal/util"
	gojautil "seanime/internal/util/goja"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/imroc/req/v3"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
)

const (
	maxConcurrentRequests = 50
	defaultTimeout        = 35 * time.Second
)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Fetch
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// newFetchClient returns the client one fetch request is sent with: by default one that looks like
// Chrome (to get past Cloudflare), or a plain one when the extension asks for noCloudflareBypass.
//
// Garceslab Anime (refactor S-18b (c)): the two clients were package variables, and every request
// sent from a clone of one of them. A clone gets its own transport and cookie jar, so the
// variables were only settings; building the client per request gives the same client without
// package state.
//
// Garceslab Anime (#302): the Chrome-like client checked no TLS certificates
// (EnableInsecureSkipVerify), so anyone between the server and a site could read and change what
// an extension sent and received. Both clients now check them. The Chrome TLS fingerprint does not
// need the check off: req hands the certificate authorities and the host name to uTLS, which
// verifies the server like crypto/tls (TestFetchAcceptsTrustedCertificate,
// TestFetchRejectsBadCertificate). rootCAs, when set, replaces the system authorities (tests).
func newFetchClient(noCloudflareBypass bool, rootCAs *x509.CertPool) *req.Client {
	var c *req.Client
	if noCloudflareBypass {
		c = req.C().
			SetTimeout(defaultTimeout)
	} else {
		c = req.C().
			SetUserAgent("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36").
			SetTimeout(defaultTimeout).
			ImpersonateChrome()
	}
	if rootCAs != nil {
		c.GetTLSClientConfig().RootCAs = rootCAs
	}
	return c
}

type Fetch struct {
	vm             *goja.Runtime
	fetchSem       chan struct{}
	vmResponseCh   chan func()
	closed         atomic.Bool
	allowedDomains []string // empty = allow all domains
	rules          []accessRule
	anilistToken   string
	extensionId    string

	// Garceslab Anime: respMu lets Close close vmResponseCh only once no request goroutine is
	// sending on it; done unblocks the senders waiting on a full channel.
	respMu    sync.RWMutex
	done      chan struct{}
	closeOnce sync.Once

	// Garceslab Anime (#271): deliver, when set, runs a response callback on the runtime from the
	// request goroutine that has the response (BindFetch, BindFetchScheduled). Without it the
	// callbacks go to vmResponseCh for the caller's own loop (NewFetch, plugin ctx.fetch). A
	// loop per runtime never ended, because nothing closes the channel when a pool drops its
	// runtime, and it kept the runtime alive.
	deliver func(fn func())

	// Garceslab Anime (#302): test seams. rootCAs, when set, replaces the system certificate
	// authorities (a test trusts its own TLS server); lookupIP, when set, replaces DNS for the
	// private-address check of redirects.
	rootCAs  *x509.CertPool
	lookupIP func(ctx context.Context, host string) ([]netip.Addr, error)
}

func (f *Fetch) SetAnilistToken(token string) {
	f.anilistToken = token
}

// accessRule represents a pre-parsed allowed domain pattern
type accessRule struct {
	scheme     string
	host       string
	path       string
	wildcard   bool // matches *
	subdomain  bool // matches *.example.com
	pathPrefix bool // matches /path/* instead of exact /path
	port       string
}

// whitelistedDomains are the domains every extension may reach, whatever its allowed domains.
func whitelistedDomains() []string {
	return []string{
		"api.github.com",
		"raw.githubusercontent.com",
		"shikimori.one",
		"anilist.co",
		"graphql.anilist.co",
		"myanimelist.net",
		"*.myanimelist.net",
		"seanime.app",
		"trakt.tv",
		"*.trakt.tv",
		"kitsu.io",
		"api.simkl.com",
		"simkl.com",
		"*.gstatic.com",
		"*.googleapis.com",
	}
}

func NewFetch(extensionId string, vm *goja.Runtime, allowedDomains []string) *Fetch {
	f := &Fetch{
		vm:             vm,
		fetchSem:       make(chan struct{}, maxConcurrentRequests),
		vmResponseCh:   make(chan func(), maxConcurrentRequests),
		done:           make(chan struct{}),
		allowedDomains: allowedDomains,
		extensionId:    extensionId,
	}
	f.allowedDomains = lo.Uniq(append(f.allowedDomains, whitelistedDomains()...))
	f.compileRules()

	return f
}

// CompileRules parses allowedDomains into efficient accessRules.
// Call this once when initializing Fetch or updating configuration.
func (f *Fetch) compileRules() {
	f.rules = make([]accessRule, 0, len(f.allowedDomains))

	for _, pattern := range f.allowedDomains {
		if pattern == "*" {
			f.rules = append(f.rules, accessRule{wildcard: true})
			continue
		}

		// Ensure we can parse it by adding a scheme if missing
		parseStr := pattern
		if !strings.Contains(pattern, "://") {
			parseStr = "https://" + pattern
		}

		u, err := url.Parse(parseStr)
		if err != nil {
			continue
		}

		rule := accessRule{
			host: u.Hostname(),
			path: u.Path,
			port: u.Port(),
		}

		// If the original pattern had a scheme, enforce it
		if strings.Contains(pattern, "://") {
			rule.scheme = u.Scheme
		}

		// Check for subdomain wildcard (*.example.com)
		// We check the original string because url.Parse might mess up the asterisk
		if strings.HasPrefix(pattern, "*.") || strings.HasPrefix(u.Hostname(), "*.") {
			rule.subdomain = true
			rule.host = strings.TrimPrefix(rule.host, "*.")
		}

		// Trailing slash indicates a prefix match for paths
		if strings.HasSuffix(pattern, "/") {
			rule.pathPrefix = true
		}

		f.rules = append(f.rules, rule)
	}
}

func (f *Fetch) ResponseChannel() <-chan func() {
	return f.vmResponseCh
}

func (f *Fetch) Close() {
	// Garceslab Anime: closing the channel while a request goroutine sent on it was a data race
	// (and a "send on closed channel" panic). Stop new sends first, then close.
	f.closeOnce.Do(func() {
		f.closed.Store(true)
		close(f.done)
		f.respMu.Lock()
		close(f.vmResponseCh)
		f.respMu.Unlock()
	})
}

// Garceslab Anime: respond hands fn to the runtime's loop (or runs it through deliver), or drops
// it once the Fetch is closed.
func (f *Fetch) respond(fn func()) {
	if f.deliver != nil {
		if f.closed.Load() {
			return
		}
		f.deliver(fn)
		return
	}
	f.respMu.RLock()
	defer f.respMu.RUnlock()
	if f.closed.Load() {
		return
	}
	select {
	case f.vmResponseCh <- fn:
	case <-f.done:
	}
}

type fetchOptions struct {
	Method             string
	Body               goja.Value
	Headers            map[string]string
	Timeout            int // seconds
	NoCloudFlareBypass bool
	Redirect           string
	Signal             *goja.Object // AbortSignal
}

type fetchResult struct {
	body        []byte
	request     *req.Request
	response    *req.Response
	originalURL string
	json        interface{}
}

// BindFetch binds the fetch function to the VM
func BindFetch(extensionId string, vm *goja.Runtime, allowedDomains ...[]string) *Fetch {

	ad := []string{"*"}
	if len(allowedDomains) > 0 {
		ad = allowedDomains[0]
	}

	// Create a new Fetch instance
	f := NewFetch(extensionId, vm, ad)

	// Garceslab Anime: the request goroutine runs the promise callbacks on vm while the goroutine
	// that called into vm may still be using it, so both hold gojautil.RuntimeLock(vm). The recover
	// is per callback. (#271) There is no response loop: a runtime that is no longer used keeps no
	// goroutine, and it is freed once its requests have finished.
	f.deliver = func(fn func()) {
		lock := gojautil.RuntimeLock(vm)
		lock.Lock()
		defer lock.Unlock()
		defer func() {
			if r := recover(); r != nil {
				log.Warn().Msgf("extension: response channel panic: %v", r)
			}
		}()
		fn()
	}
	_ = vm.Set("fetch", f.Fetch)

	return f
}

// Garceslab Anime (#154): BindFetchScheduled is BindFetch for a runtime owned by a scheduler (the
// plugin UI runtime): the promise callbacks run as scheduler jobs, like ctx.fetch's, instead of
// under RuntimeLock, which the scheduler doesn't hold.
func BindFetchScheduled(extensionId string, vm *goja.Runtime, scheduler gojautil.AsyncScheduler, allowedDomains []string) *Fetch {
	f := NewFetch(extensionId, vm, allowedDomains)

	// (#271) The request goroutine queues the callback itself; no loop outlives the runtime.
	f.deliver = func(fn func()) {
		scheduler.ScheduleAsync(func() error {
			fn()
			return nil
		})
	}
	_ = vm.Set("fetch", f.Fetch)

	return f
}

func (f *Fetch) isURLAllowed(urlStr string) bool {
	u, err := url.Parse(urlStr)
	if err != nil {
		return false
	}
	return f.matchesRules(u, true)
}

// matchesRules reports whether u matches one of the allowed-domain rules. With useWildcard false
// the "*" rule is skipped: only a rule that names u's host counts.
func (f *Fetch) matchesRules(u *url.URL, useWildcard bool) bool {
	if len(f.rules) == 0 {
		return false
	}

	targetHost := u.Hostname()
	targetPort := u.Port()

	for _, rule := range f.rules {
		if rule.wildcard {
			if useWildcard {
				return true
			}
			continue
		}

		// 1. Scheme Check (only if rule specifies one)
		if rule.scheme != "" && rule.scheme != u.Scheme {
			continue
		}

		// 2. Host Check
		hostMatches := false
		if rule.subdomain {
			// Matches domain.com or sub.domain.com
			if targetHost == rule.host || strings.HasSuffix(targetHost, "."+rule.host) {
				hostMatches = true
			}
		} else {
			// Exact match or localhost special handling
			if targetHost == rule.host {
				hostMatches = true
			} else if rule.host == "localhost" && (targetHost == "127.0.0.1" || targetHost == "::1") {
				// simple localhost alias handling
				hostMatches = true
			}
		}

		if !hostMatches {
			continue
		}

		// 3. Port Check (only if rule specifies one)
		if rule.port != "" && rule.port != targetPort {
			continue
		}

		// 4. Path Check
		if rule.path != "" && rule.path != "/" {
			if rule.pathPrefix {
				// /api/ allows /api/v1
				if !strings.HasPrefix(u.Path, rule.path) {
					continue
				}
			} else {
				// /api allows /api but not /api/v1
				// handle trailing slash ambiguity for exact matches
				cleanRule := strings.TrimSuffix(rule.path, "/")
				cleanTarget := strings.TrimSuffix(u.Path, "/")
				if cleanRule != cleanTarget {
					continue
				}
			}
		}

		return true
	}

	return false
}

// maxFetchRedirects is how many redirects a fetch follows, req's default.
const maxFetchRedirects = 10

// Garceslab Anime (#302): checkRedirect is the redirect policy of every followed redirect. The
// allowed domains were checked only on the first URL, so a server on an allowed domain (or anyone
// able to change its answer) could send the extension to any other site, or to the machine and
// the local network the server runs on. Every hop now goes through the same checks as the first
// URL (allowed domains, strict mode), and:
//   - only http and https: no redirect to file:, data: or anything else;
//   - a redirect from a public address to a private or loopback one is refused unless an
//     allowed-domain rule names that host (the "*" rule doesn't count). An extension that may
//     reach every domain can fetch a local address directly, but a site it fetches must not be
//     able to point it there. A redirect back to the host the extension asked for, or sent by a
//     host on a private address, is not limited.
func (f *Fetch) checkRedirect(r *http.Request, via []*http.Request) error {
	target := r.URL
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("network access denied: redirect to '%s' refused, fetch follows only http and https redirects", target.Redacted())
	}
	if !f.matchesRules(target, true) {
		return fmt.Errorf("network access denied: redirect to '%s' does not match any allowed domain patterns", target.Redacted())
	}
	if err := security.ValidateOutboundUrl(target.String()); err != nil {
		return fmt.Errorf("network access denied: redirect to '%s': %w", target.Redacted(), err)
	}
	if len(via) == 0 || via[0].URL == nil || via[len(via)-1].URL == nil {
		return nil
	}
	// The extension asked for via[0] itself; via[len(via)-1] is the hop that sent this redirect.
	first, from := via[0].URL, via[len(via)-1].URL
	if strings.EqualFold(target.Hostname(), first.Hostname()) || f.matchesRules(target, false) {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	// A host that doesn't resolve counts as private: refusing it costs nothing, the request to it
	// would fail anyway.
	if targetPrivate, resolved := f.hostIsPrivate(ctx, target.Hostname()); !targetPrivate && resolved {
		return nil
	}
	if fromPrivate, _ := f.hostIsPrivate(ctx, from.Hostname()); fromPrivate {
		return nil
	}
	return fmt.Errorf("network access denied: redirect from '%s' to '%s' refused, a site may not send an extension to a private or local address that isn't in its allowed domains", from.Host, target.Redacted())
}

// hostIsPrivate reports whether host is a loopback or private network address, or a name that
// resolves to one; resolved is false when the name could not be resolved.
func (f *Fetch) hostIsPrivate(ctx context.Context, host string) (private bool, resolved bool) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true, true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return security.IsPrivateNetworkAddr(addr), true
	}
	lookup := f.lookupIP
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	addrs, err := lookup(ctx, host)
	if err != nil || len(addrs) == 0 {
		return false, false
	}
	for _, addr := range addrs {
		if security.IsPrivateNetworkAddr(addr) {
			return true, true
		}
	}
	return false, true
}

func (f *Fetch) Fetch(call goja.FunctionCall) goja.Value {
	defer func() {
		if r := recover(); r != nil {
			log.Warn().Str("id", f.extensionId).Msgf("extension: fetch panic: %v", r)
		}
	}()

	promise, resolve, reject := f.vm.NewPromise()

	// Input validation
	if len(call.Arguments) == 0 {
		PanicThrowTypeError(f.vm, "fetch requires at least 1 argument")
	}

	url, ok := call.Argument(0).Export().(string)
	if !ok {
		PanicThrowTypeError(f.vm, "URL parameter must be a string")
	}

	// Parse options
	options := fetchOptions{
		Method:             "GET",
		Timeout:            int(defaultTimeout.Seconds()),
		NoCloudFlareBypass: false,
		Redirect:           "follow",
	}

	var reqBody interface{}
	var reqContentType string

	if len(call.Arguments) > 1 {
		rawOpts := call.Argument(1).ToObject(f.vm)
		if rawOpts != nil && !goja.IsUndefined(rawOpts) {

			if o := rawOpts.Get("method"); o != nil && !goja.IsUndefined(o) {
				if v, ok := o.Export().(string); ok {
					options.Method = strings.ToUpper(v)
				}
			}
			if o := rawOpts.Get("timeout"); o != nil && !goja.IsUndefined(o) {
				if v, ok := o.Export().(int); ok {
					options.Timeout = v
				}
			}
			if o := rawOpts.Get("headers"); o != nil && !goja.IsUndefined(o) {
				if v, ok := o.Export().(map[string]interface{}); ok {
					for k, interf := range v {
						if str, ok := interf.(string); ok {
							if options.Headers == nil {
								options.Headers = make(map[string]string)
							}
							options.Headers[k] = str
						}
					}
				}
			}

			options.Body = rawOpts.Get("body")

			if o := rawOpts.Get("noCloudflareBypass"); o != nil && !goja.IsUndefined(o) {
				if v, ok := o.Export().(bool); ok {
					options.NoCloudFlareBypass = v
				}
			}

			if o := rawOpts.Get("redirect"); o != nil && !goja.IsUndefined(o) {
				if v, ok := o.Export().(string); ok {
					options.Redirect = v
				}
			}

			if o := rawOpts.Get("signal"); o != nil && !goja.IsUndefined(o) {
				if signalObj := o.ToObject(f.vm); signalObj != nil {
					options.Signal = signalObj
				}
			}
		}
	}

	// Garceslab Anime: read the AbortSignal here, on the runtime's goroutine. The request goroutine
	// used to call signal.aborted and signal._getContext() itself, which raced with the runtime.
	signalAborted := false
	var signalCtx context.Context
	if options.Signal != nil {
		if abortedValue := options.Signal.Get("aborted"); abortedValue != nil && !goja.IsUndefined(abortedValue) && abortedValue.ToBoolean() {
			signalAborted = true
		}
		if callable, ok := goja.AssertFunction(options.Signal.Get("_getContext")); ok {
			if ctxVal, err := callable(goja.Undefined()); err == nil {
				if ctx, ok := ctxVal.Export().(context.Context); ok {
					signalCtx = ctx
				}
			}
		}
	}

	switch options.Redirect {
	case "follow", "manual", "error":
	default:
		reject(NewError(f.vm, fmt.Errorf("invalid redirect option: %s", options.Redirect)))
		return f.vm.ToValue(promise)
	}

	// Check if URL is allowed based on domain restrictions
	if !f.isURLAllowed(url) {
		reject(NewError(f.vm, fmt.Errorf("network access denied: URL '%s' does not match any allowed domain patterns", url)))
		return f.vm.ToValue(promise)
	}

	if err := security.ValidateOutboundUrl(url); err != nil {
		reject(NewError(f.vm, err))
		return f.vm.ToValue(promise)
	}

	if options.Body != nil && !goja.IsUndefined(options.Body) {
		if fd, ok := getFormDataFromValue(f.vm, options.Body); ok {
			body, mp := fd.GetBuffer()
			reqBody = body
			reqContentType = mp.FormDataContentType()
		} else {
			switch v := options.Body.Export().(type) {
			case string:
				reqBody = v
			case io.Reader:
				reqBody = v
			case []byte:
				reqBody = v
			case *goja.ArrayBuffer:
				reqBody = v.Bytes()
			case goja.ArrayBuffer:
				reqBody = v.Bytes()
			case map[string]interface{}:
				reqBody = v
				reqContentType = "application/json"
			default:
				reqBody = options.Body.String()
			}
		}
	}

	go func() {
		defer util.HandlePanicInModuleThen("goja/goja_bindings/Fetch", func() {})
		if f.closed.Load() {
			return
		}
		// Acquire semaphore
		f.fetchSem <- struct{}{}
		defer func() { <-f.fetchSem }()

		// Check if signal is already aborted
		if signalAborted || (signalCtx != nil && signalCtx.Err() != nil) {
			f.respond(func() {
				reason := options.Signal.Get("reason")
				if !goja.IsUndefined(reason) && !goja.IsNull(reason) {
					_ = reject(f.vm.ToValue(reason))
				} else {
					_ = reject(NewError(f.vm, fmt.Errorf("AbortError: The operation was aborted")))
				}
			})
			return
		}

		log.Trace().Str("id", f.extensionId).Str("url", url).Str("method", options.Method).Msgf("extension: Network request")

		// Create request with timeout
		reqClient := newFetchClient(options.NoCloudFlareBypass, f.rootCAs).SetTimeout(time.Duration(options.Timeout) * time.Second)
		switch options.Redirect {
		case "manual":
			reqClient.SetRedirectPolicy(req.NoRedirectPolicy())
		case "error":
			reqClient.SetRedirectPolicy(func(req *http.Request, via []*http.Request) error {
				return fmt.Errorf("redirect mode error: received redirect to %s", req.URL.String())
			})
		default:
			// (#302) Every hop is checked like the first URL.
			reqClient.SetRedirectPolicy(req.MaxRedirectPolicy(maxFetchRedirects), f.checkRedirect)
		}

		request := reqClient.R()

		// Set headers
		for k, v := range options.Headers {
			request.SetHeader(k, v)
		}

		if reqContentType != "" {
			request.SetContentType(reqContentType)
		}

		// Set body if present
		if reqBody != nil {
			request.SetBody(reqBody)
		}

		// Set context from AbortSignal if provided
		if signalCtx != nil {
			request.SetContext(signalCtx)
		}

		var result fetchResult
		var resp *req.Response
		var err error

		switch options.Method {
		case "GET":
			resp, err = request.Get(url)
		case "POST":
			resp, err = request.Post(url)
		case "PUT":
			resp, err = request.Put(url)
		case "DELETE":
			resp, err = request.Delete(url)
		case "PATCH":
			resp, err = request.Patch(url)
		case "HEAD":
			resp, err = request.Head(url)
		case "OPTIONS":
			resp, err = request.Options(url)
		default:
			resp, err = request.Send(options.Method, url)
		}

		if err != nil {
			f.respond(func() {
				_ = reject(NewError(f.vm, err))
			})
			return
		}

		rawBody := resp.Bytes()
		result.body = rawBody
		result.response = resp
		result.request = request
		result.originalURL = url

		if len(rawBody) > 0 {
			var data interface{}
			if err := json.Unmarshal(rawBody, &data); err != nil {
				result.json = nil
			} else {
				result.json = data
			}
		}

		f.respond(func() {
			_ = resolve(result.toGojaObject(f.vm))
		})
	}()

	return f.vm.ToValue(promise)
}

// Garceslab Anime: finalURL is the URL of the last request, after redirects. f.response.Request is
// req's own request, which keeps the first URL, so "url" never changed after a redirect and
// "redirected" was always false (TestFetchRedirectOptions/follow).
func (f *fetchResult) finalURL() string {
	if f.response.Response != nil && f.response.Response.Request != nil && f.response.Response.Request.URL != nil {
		return f.response.Response.Request.URL.String()
	}
	if f.response.Request != nil && f.response.Request.URL != nil {
		return f.response.Request.URL.String()
	}
	return f.originalURL
}

func (f *fetchResult) toGojaObject(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("status", f.response.StatusCode)
	_ = obj.Set("statusText", f.response.Status)
	_ = obj.Set("method", f.request.Method)
	_ = obj.Set("rawHeaders", f.response.Header)
	_ = obj.Set("ok", f.response.IsSuccessState())
	_ = obj.Set("url", f.finalURL())
	_ = obj.Set("body", f.body)

	headers := make(map[string]string)
	for k, v := range f.response.Header {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}
	_ = obj.Set("headers", headers)

	cookies := make(map[string]string)
	for _, cookie := range f.response.Cookies() {
		cookies[cookie.Name] = cookie.Value
	}
	_ = obj.Set("cookies", cookies)
	_ = obj.Set("redirected", f.originalURL != "" && f.finalURL() != f.originalURL)
	_ = obj.Set("contentType", f.response.Header.Get("Content-Type"))
	_ = obj.Set("contentLength", f.response.ContentLength)

	_ = obj.Set("text", func() string {
		return string(f.body)
	})

	_ = obj.Set("json", func(call goja.FunctionCall) (ret goja.Value) {
		return vm.ToValue(f.json)
	})

	return obj
}
