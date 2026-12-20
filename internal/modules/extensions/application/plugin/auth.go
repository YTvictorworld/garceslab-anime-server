package plugin

import (
	"errors"
	goja_bindings "seanime/internal/modules/extensions/application/gojabindings"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/modules/extensions/application/plugin/prompt"
	extension "seanime/internal/modules/extensions/contracts"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

func (a *AppContextImpl) bindAuthObj(vm *goja.Runtime, ext *extension.Extension, scheduler *gojautil.Scheduler) *goja.Object {
	authObj := vm.NewObject()
	cache := newPromptCache()

	_ = authObj.Set("login", func(token string) goja.Value {
		return a.authAction(vm, scheduler, ext, prompt.Options{
			Kind:     "auth",
			Action:   "log in to AniList",
			Resource: "AniList account",
			Message:  "Allow \"" + ext.Name + "\" to log in to AniList?",
			Cache:    cache,
			CacheKey: promptKey("auth", "login", "anilist"),
		}, func() error {
			if token == "" {
				return errors.New("token is empty")
			}
			login := a.mods().auth.Login
			if login == nil {
				return errors.New("auth login not set")
			}
			return login(token)
		})
	})

	_ = authObj.Set("logout", func() goja.Value {
		return a.authAction(vm, scheduler, ext, prompt.Options{
			Kind:     "auth",
			Action:   "log out of AniList",
			Resource: "AniList account",
			Message:  "Allow \"" + ext.Name + "\" to log out of AniList?",
			Cache:    cache,
			CacheKey: promptKey("auth", "logout", "anilist"),
		}, func() error {
			logout := a.mods().auth.Logout
			if logout == nil {
				return errors.New("auth logout not set")
			}
			return logout()
		})
	})

	return authObj
}

func (a *AppContextImpl) BindAuthToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {
	_ = logger
	_ = obj.Set("auth", a.bindAuthObj(vm, ext, scheduler))
}

func (a *AppContextImpl) authAction(vm *goja.Runtime, scheduler *gojautil.Scheduler, ext *extension.Extension, opts prompt.Options, run func() error) goja.Value {
	promise, resolve, reject := vm.NewPromise()

	go func() {
		err := a.ask(ext, opts)
		if err == nil {
			err = run()
		}

		scheduler.ScheduleAsync(func() error {
			if err != nil {
				reject(goja_bindings.NewErrorString(vm, err.Error()))
				return nil
			}
			resolve(vm.ToValue(true))
			return nil
		})
	}()

	return vm.ToValue(promise)
}
