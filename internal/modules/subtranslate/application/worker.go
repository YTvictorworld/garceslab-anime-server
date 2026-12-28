package application

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/markers"
	"seanime/internal/modules/subtranslate/domain/translate"
	"seanime/internal/shared/logging"
)

// maxExtractFails is how many readings in a row may fail before the episode is finished with the
// lines already read.
const maxExtractFails = 4

// seekSettle is how long a position must stay before in-flight chunks that no longer matter
// are cancelled (repeated quick seeks, A3.6).
const seekSettle = 300 * time.Millisecond

func (s *Service) schedulerLoop(ctx context.Context) {
	for {
		s.schedule(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-s.d.Clock.After(time.Second):
		}
	}
}

// schedule starts the extraction and the chunks the GPU should do now.
func (s *Service) schedule(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	st, _, online := s.current()
	if !st.Enabled {
		return
	}
	s.mu.Lock()
	now := s.d.Clock.Now()
	signs := domain.SignsMode(st.Signs)
	// A job with every line done and nothing running finishes here too: after a restart, or
	// when a settings change left nothing to translate (the other finish points are the end of
	// a chunk and of an extraction).
	var finish []*liveJob
	for _, lj := range s.live {
		if lj.complete && !lj.extracting && len(lj.inflight) == 0 && lj.job.Kind == KindTranslate {
			if total, done, _ := lj.counts(lj.translatable(signs)); done == total {
				finish = append(finish, lj)
			}
		}
	}
	s.cancelStaleChunks(now, signs)
	if s.extractN == 0 {
		if lj := s.nextExtraction(now); lj != nil {
			s.startExtraction(ctx, lj)
		}
	}
	// The thermal guard holds new chunks while the machine runs hot (the running ones finish).
	// The optional pause between batches (quieter fans, a cooler GPU).
	pacing := now.Before(s.nextChunkAt)
	for online && !pacing && !s.thermal.Paused() && s.running < st.Slots {
		lj, chunk, ok := s.bestChunk(now, signs, st.Slots)
		if !ok || !s.startChunk(ctx, st, lj, chunk) {
			break
		}
	}
	s.mu.Unlock()
	for _, lj := range finish {
		s.finishJob(lj)
	}
}

// nextExtraction picks the unfinished source with the best priority.
func (s *Service) nextExtraction(now time.Time) *liveJob {
	var best *liveJob
	for _, lj := range s.live {
		if lj.complete || lj.extracting || now.Before(lj.retryAt) || !lj.job.Status.Active() || lj.job.Kind != KindTranslate {
			continue
		}
		if best == nil || lj.priority(now) < best.priority(now) || lj.priority(now) == best.priority(now) && lj.job.CreatedAt.Before(best.job.CreatedAt) {
			best = lj
		}
	}
	return best
}

type pick struct {
	lj    *liveJob
	chunk domain.Chunk
	lines []domain.Line
	rank  int
	ahead time.Duration
}

// bestChunk ranks the next chunk of every job (A3.11): watched jobs' urgent, ahead, cushion and
// gap needs, then started jobs, manual, prefetch; least ahead first; then the oldest.
func (s *Service) bestChunk(now time.Time, signs domain.SignsMode, slots int) (*liveJob, pick, bool) {
	var best *pick
	for _, lj := range s.live {
		if !lj.job.Status.Active() || len(lj.lines) == 0 || lj.job.Kind != KindTranslate {
			continue
		}
		lines := lj.translatable(signs)
		in := lj.planInput(lines, now, slots)
		c, ok := domain.NextChunk(in)
		if !ok {
			continue
		}
		p := pick{lj: lj, chunk: c, lines: lines, rank: domain.Rank(lj.priority(now), c.Need), ahead: domain.MinAhead(in.Lines, in.Done, in.Viewers)}
		if best == nil || p.rank < best.rank || p.rank == best.rank && (p.ahead < best.ahead ||
			p.ahead == best.ahead && lj.job.CreatedAt.Before(best.lj.job.CreatedAt)) {
			pp := p
			best = &pp
		}
	}
	if best == nil {
		return nil, pick{}, false
	}
	return best.lj, *best, true
}

// cancelStaleChunks cancels, once a seek settled, the in-flight chunks that touch no viewer's
// urgent window while some viewer's window still has work (A3.6). Validated lines are kept.
func (s *Service) cancelStaleChunks(now time.Time, signs domain.SignsMode) {
	for _, lj := range s.live {
		if lj.seekAt.IsZero() || now.Sub(lj.seekAt) < seekSettle {
			continue
		}
		lj.seekAt = time.Time{}
		viewers := lj.watchingViewers(now)
		if len(viewers) == 0 {
			continue
		}
		lines := lj.translatable(signs)
		pos := map[int]int{}
		for i, l := range lines {
			pos[l.ReadOrder] = i
		}
		plan := make([]domain.PlanLine, len(lines))
		for i, l := range lines {
			plan[i] = domain.PlanLine{Index: i, Start: l.Start, End: l.End}
		}
		for _, rc := range lj.chunks {
			idx := make([]int, 0, len(rc.lines))
			for _, ro := range rc.lines {
				if i, ok := pos[ro]; ok {
					idx = append(idx, i)
				}
			}
			if rc.need != domain.NeedUrgent && !domain.Overlaps(plan, idx, viewers) {
				rc.cancel()
			}
		}
	}
}

// startChunk marks the chunk in flight and translates it in a goroutine. Called with s.mu held;
// false when the job went away meanwhile (cancelled while its translator was built).
func (s *Service) startChunk(ctx context.Context, st StoredSettings, lj *liveJob, p pick) bool {
	// A translator never changes once built (several slots use it at once); a new glossary or
	// server builds a new one for the next chunk.
	if lj.translator == nil {
		job, glossary, llm := lj.job, append([]domain.GlossaryEntry(nil), lj.glossary...), s.llm
		s.mu.Unlock()
		tr := s.newTranslator(ctx, st, job, glossary, llm)
		s.mu.Lock()
		if s.live[job.ID] != lj {
			return false
		}
		if lj.translator == nil {
			lj.translator = tr
		}
	}
	for _, idx := range p.chunk.Lines {
		if lj.inflight[p.lines[idx].ReadOrder] {
			return false // taken meanwhile; plan again
		}
		if _, done := lj.done[p.lines[idx].ReadOrder]; done {
			return false
		}
	}
	readOrders := make([]int, len(p.chunk.Lines))
	for i, idx := range p.chunk.Lines {
		readOrders[i] = p.lines[idx].ReadOrder
		lj.inflight[readOrders[i]] = true
	}
	cctx, cancel := context.WithCancel(ctx)
	lj.chunkSeq++
	id := lj.chunkSeq
	lj.chunks[id] = &runningChunk{lines: readOrders, need: p.chunk.Need, cancel: cancel, gen: lj.gen}
	if lj.job.Status != domain.JobTranslating {
		lj.job.Status = domain.JobTranslating
	}
	in := s.chunkInput(lj, p.lines, p.chunk.Lines)
	tr := lj.translator
	s.running++
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		s.runChunk(cctx, lj, id, tr, in, readOrders)
	}()
	return true
}

// chunkInput builds the lines and their context: up to 6 lines before (with their translation
// when done, else only the source) and 3 after.
func (s *Service) chunkInput(lj *liveJob, lines []domain.Line, idx []int) ChunkInput {
	var in ChunkInput
	for _, i := range idx {
		l := lines[i]
		m := domain.Mask(lj.codec, l.Text)
		in.Lines = append(in.Lines, ChunkLine{ID: l.ReadOrder, Start: l.Start, End: l.End, Speaker: l.Name, Masked: m, Break: domain.MayBreak(lj.codec, l)})
	}
	first, last := idx[0], idx[len(idx)-1]
	for i := first - 6; i < first; i++ {
		if i < 0 {
			continue
		}
		l := lines[i]
		cp := ContextPair{Src: domain.Mask(lj.codec, l.Text).Text}
		if d, ok := lj.done[l.ReadOrder]; ok && !d.Fallback {
			cp.Tgt = domain.Mask(lj.codec, d.Text).Text
		}
		in.Before = append(in.Before, cp)
	}
	for i := last + 1; i < len(lines) && i <= last+3; i++ {
		in.After = append(in.After, domain.PlainText(lj.codec, lines[i].Text))
	}
	return in
}

func (s *Service) newTranslator(ctx context.Context, st StoredSettings, job Job, extra []domain.GlossaryEntry, llm LLM) *ChunkTranslator {
	pair, err := s.langs.NewPair(job.SourceLang, job.Target)
	if err != nil {
		pair, _ = s.langs.NewPair("en", job.Target)
	}
	preset := presetOrDefault(job.Preset)
	preset.Honorifics = st.Honorifics
	model := st.ModelFor(job.Preset)
	tr := &ChunkTranslator{LLM: llm, Pair: pair, Preset: preset, Model: model, Hint: translate.HintFor(model), Log: s.d.Log, DebugText: s.d.DebugText,
		ContextTokens: st.ContextTokens}
	glossary, err := s.loadGlossary(ctx, job.MediaID)
	if err == nil {
		tr.Glossary = domain.Merge(glossary, extra)
	}
	if s.d.Catalog != nil {
		if info, err := s.d.Catalog.Series(ctx, job.MediaID); err == nil {
			tr.Series = info.Title
			if info.Synopsis != "" {
				tr.Series += ". " + firstSentence(info.Synopsis)
			}
		}
	}
	return tr
}

func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, ".!?"); i > 0 && i < 240 {
		return s[:i+1]
	}
	if len(s) > 240 {
		return s[:240]
	}
	return s
}

// loadGlossary returns the series glossary, seeding it from the catalog the first time (A3.8).
func (s *Service) loadGlossary(ctx context.Context, mediaID int) ([]domain.GlossaryEntry, error) {
	s.glossaryMu.Lock()
	defer s.glossaryMu.Unlock()
	g, err := s.d.Store.Glossary(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	if len(g) == 0 && s.d.Catalog != nil {
		if info, err := s.d.Catalog.Series(ctx, mediaID); err == nil {
			g = domain.SeedEntries(mediaID, info.CharacterNames, info.Titles)
			if len(g) > 0 {
				_ = s.d.Store.SaveGlossary(ctx, mediaID, g)
			}
		}
	}
	global, err := s.d.Store.Glossary(ctx, 0)
	if err == nil {
		g = append(g, global...)
	}
	return g, nil
}

// runChunk translates one chunk (the translation memory first) and records the results.
func (s *Service) runChunk(ctx context.Context, lj *liveJob, id int64, tr *ChunkTranslator, in ChunkInput, readOrders []int) {
	start := s.d.Clock.Now()
	s.mu.Lock()
	job := lj.job
	s.mu.Unlock()

	// Lines already in the translation memory don't go to the model (A3.12). A remembered
	// translation with leftovers of the reply format (saved before the reply parser and the line
	// checks caught them) is not reused: the line is translated again and the memory overwritten.
	memory := map[string]string{}
	var keys []string
	for _, l := range in.Lines {
		keys = append(keys, memoryKey(l.Masked.Text))
	}
	if m, err := s.d.Store.MemoryLookup(ctx, job.MediaID, job.Target, keys); err == nil {
		memory = m
	}
	var send ChunkInput
	send.Before, send.After = in.Before, in.After
	results := map[int]LineResult{}
	for _, l := range in.Lines {
		if t, ok := memory[memoryKey(l.Masked.Text)]; ok && l.Masked.Check(t).OK() && memoryClean(l, t) {
			results[l.ID] = LineResult{ID: l.ID, Text: t, Final: finalText(l, t)}
			continue
		}
		send.Lines = append(send.Lines, l)
	}
	var stats ChunkStats
	var props []domain.GlossaryProposal
	var err error
	if len(send.Lines) > 0 {
		var res []LineResult
		res, stats, props, err = tr.TranslateChunk(ctx, send)
		for i, r := range res {
			if i < len(send.Lines) && !r.Fallback && r.Text != "" {
				r.Final = finalText(send.Lines[i], r.Text)
				if r.WithoutInnerTags {
					r.Final = finalText(ChunkLine{Masked: send.Lines[i].Masked.WithoutTags(), Break: send.Lines[i].Break}, r.Text)
				}
			}
			results[r.ID] = r
		}
	}
	s.finishChunk(ctx, lj, id, in, readOrders, results, stats, props, err, s.d.Clock.Now().Sub(start))
}

// memoryClean: a remembered translation has no leftovers of the reply format, unless the source
// line has the same pattern.
func memoryClean(l ChunkLine, t string) bool {
	return !translate.HasFormatDebris(markers.Plain(t)) || translate.HasFormatDebris(markers.Plain(l.Masked.Text))
}

func memoryKey(masked string) string { return strings.Join(strings.Fields(masked), " ") }

// finalText re-breaks a long dialogue line and restores its tags.
func finalText(l ChunkLine, text string) string {
	if l.Break {
		text = domain.BreakLine(text)
	}
	return l.Masked.Restore(text)
}

// finishChunk records a chunk's results (or releases its lines when it failed).
func (s *Service) finishChunk(ctx context.Context, lj *liveJob, id int64, in ChunkInput, readOrders []int, results map[int]LineResult,
	stats ChunkStats, props []domain.GlossaryProposal, err error, wall time.Duration) {
	st, _, _ := s.current()
	defer func() {
		s.mu.Lock()
		s.running--
		if st.BatchPauseSec > 0 {
			s.nextChunkAt = s.d.Clock.Now().Add(time.Duration(st.BatchPauseSec) * time.Second)
		}
		s.mu.Unlock()
		s.poke()
	}()
	s.mu.Lock()
	gen := int64(-1)
	if rc := lj.chunks[id]; rc != nil {
		gen = rc.gen
	}
	delete(lj.chunks, id)
	if gen == lj.gen {
		for _, ro := range readOrders {
			delete(lj.inflight, ro)
		}
	}
	if s.live[lj.job.ID] != lj || gen != lj.gen {
		// Cancelled or deleted meanwhile, or the job switched to another source track: nothing
		// of this chunk is kept.
		s.mu.Unlock()
		return
	}
	switch {
	case err != nil && errors.Is(err, ErrLLMUnavailable):
		s.online = false
		s.lastErr = MsgUnavailable
	case err != nil && errors.Is(err, ErrModelFailed):
		// The server answers but its model doesn't run: wait (the health check tries again
		// in a minute) and say why on the settings page.
		s.online = false
		s.lastErr = MsgModelFailed
	case err == nil && s.lastErr == MsgModelFailed:
		s.lastErr = "" // the model runs again
	}
	var parts []PartLine
	memory := map[string]string{}
	var pairs []domain.TranslatedPair
	for _, l := range in.Lines {
		r, ok := results[l.ID]
		if !ok || r.Final == "" && !r.Fallback {
			continue
		}
		if r.Fallback && (err != nil || ctx.Err() != nil) {
			continue // not a real fallback: the chunk stopped
		}
		lj.seq++
		p := PartLine{Seq: lj.seq, ReadOrder: l.ID, Text: r.Final, Fallback: r.Fallback}
		if r.Fallback {
			p.Text = l.Masked.Restore(l.Masked.Text)
		}
		lj.done[l.ID] = p
		lj.lineSeq[l.ID] = p.Seq
		parts = append(parts, p)
		if !r.Fallback {
			memory[memoryKey(l.Masked.Text)] = r.Text
			pairs = append(pairs, domain.TranslatedPair{Source: markers.Plain(l.Masked.Text), Target: markers.Plain(r.Text)})
		}
	}
	if len(parts) > 0 {
		lj.recordSpeed(len(parts), stats.Usage, wall)
	}
	lines := lj.translatable(domain.SignsMode(st.Signs))
	total, done, fallback := lj.counts(lines)
	lj.job.LinesTotal, lj.job.LinesDone, lj.job.LinesFallback = total, done, fallback
	lj.job.UpdatedAt = s.d.Clock.Now()
	job := lj.job
	finished := lj.complete && done == total && len(lj.inflight) == 0
	clients := lj.clients()
	chunkEvent := subtranslate.Chunk{JobID: job.ID, Seq: lj.seq, DoneRanges: lj.doneRanges(lines)}
	for _, p := range parts {
		if l, ok := lj.lines[p.ReadOrder]; ok {
			chunkEvent.Lines = append(chunkEvent.Lines, renderDone(lj.codec, l, p))
		}
	}
	mediaID, target, model := job.MediaID, job.Target, job.Model
	s.mu.Unlock()

	if len(parts) > 0 {
		if err := s.d.Files.AppendParts(job.ID, parts); err != nil {
			s.d.Log.Error().Err(err).Str("job", job.ID).Msg("subtranslate: could not save translated lines")
		}
		_ = s.d.Store.MemoryPut(context.Background(), mediaID, target, model, memory)
		s.growGlossary(lj, mediaID, props, pairs, in)
		for _, c := range clients {
			s.sendToWatcher(lj, c, subtranslate.EventChunk, chunkEvent)
		}
	}
	s.persist(lj)
	s.sendStatus(lj, false)
	if finished {
		s.finishJob(lj)
	}
}

// persist saves a job's current state. Saves of one job are serialized and each one writes the
// state at that moment, so an older state never lands after a newer one. A job that is no longer
// live is saved only in a final state (cancelled, done, failed): a late save of a stale copy
// never brings it back.
func (s *Service) persist(lj *liveJob) {
	lj.persistMu.Lock()
	defer lj.persistMu.Unlock()
	s.mu.Lock()
	if s.live[lj.job.ID] != lj && lj.job.Status.Active() {
		s.mu.Unlock()
		return
	}
	lj.job.Seq = lj.seq
	job := lj.job
	s.mu.Unlock()
	if err := s.d.Store.UpdateJob(context.Background(), job); err != nil && !errors.Is(err, ErrNotFound) {
		s.d.Log.Warn().Err(err).Msg("subtranslate: could not save the job")
	}
}

// growGlossary adds the model's proposals and the memory of this chunk (never over a locked
// entry).
func (s *Service) growGlossary(lj *liveJob, mediaID int, props []domain.GlossaryProposal, pairs []domain.TranslatedPair, in ChunkInput) {
	var srcs []string
	for _, l := range in.Lines {
		srcs = append(srcs, markers.Plain(l.Masked.Text))
	}
	add := domain.AcceptProposals(mediaID, props, srcs)
	s.mu.Lock()
	lj.pairs = append(lj.pairs, pairs...)
	add = append(add, domain.MemoryEntries(mediaID, lj.pairs, 3)...)
	s.mu.Unlock()
	if len(add) == 0 {
		return
	}
	ctx := context.Background()
	s.glossaryMu.Lock()
	defer s.glossaryMu.Unlock()
	existing, err := s.d.Store.Glossary(ctx, mediaID)
	if err != nil {
		return
	}
	merged := domain.Merge(existing, add)
	if len(merged) == len(existing) {
		return
	}
	if err := s.d.Store.SaveGlossary(ctx, mediaID, merged); err == nil {
		s.mu.Lock()
		lj.glossary = merged
		lj.translator = nil
		s.mu.Unlock()
	}
}

// clients are the devices that wait for a job: the ones watching it now. A device that left the
// player, or went on to another file, no longer gets its status and lines (they reached the TV
// over the new file's own). Called with s.mu held.
func (lj *liveJob) clients() []string {
	out := make([]string, 0, len(lj.viewers))
	for c, v := range lj.viewers {
		if c != "" && v.watching {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// sendToWatcher sends a job's event to a device only if it still watches the job, checked and
// sent under s.mu: the recipients are picked before slow work (saving the lines, the glossary),
// and meanwhile the device may have switched to another file or left the player, which happens
// under s.mu too. The send only queues the message (it never blocks on the network).
func (s *Service) sendToWatcher(lj *liveJob, clientID, event string, payload any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := lj.viewers[clientID]; !ok || !v.watching {
		return
	}
	s.d.Events.SendTo(clientID, event, payload)
}

// startExtraction reads the job's source lines in a goroutine. Called with s.mu held.
func (s *Service) startExtraction(ctx context.Context, lj *liveJob) {
	lj.extracting = true
	s.extractN++
	if lj.job.Status == domain.JobQueued {
		lj.job.Status = domain.JobExtracting
	}
	focus := time.Duration(-1)
	if vs := lj.watchingViewers(s.d.Clock.Now()); len(vs) > 0 {
		focus = vs[0].Position
	} else if v := lj.startViewer(); v >= 0 {
		focus = v
	}
	job := lj.job
	needHeader := !lj.headerLoaded
	lj.linesAtExtract = len(lj.lines)
	ectx, cancel := context.WithCancel(ctx)
	lj.extractCancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		err := s.extract(ectx, lj, job, needHeader, focus)
		s.extractDone(lj, err)
	}()
}

// startViewer is the start position of the first device that asked (W0), -1 when none.
func (lj *liveJob) startViewer() time.Duration {
	for _, v := range lj.viewers {
		if v.watching {
			return v.position
		}
	}
	return -1
}

func (s *Service) extract(ctx context.Context, lj *liveJob, job Job, needHeader bool, focus time.Duration) error {
	if needHeader {
		ft, err := s.d.Extractor.Tracks(ctx, job.File)
		if err != nil {
			return err
		}
		s.mu.Lock()
		lj.codec, lj.header, lj.chapters, lj.duration = job.SourceCodec, ft.Headers[job.SourceTrack], ft.Chapters, ft.Duration
		lj.headers, lj.candidates, lj.headerLoaded = ft.Headers, candidatesOf(ft.Tracks, job), true
		s.mu.Unlock()
	}
	return s.d.Extractor.Lines(ctx, job.File, job.SourceTrack, focus, func(lines []domain.Line) error {
		s.mu.Lock()
		for _, l := range lines {
			if _, ok := lj.lines[l.ReadOrder]; ok {
				continue
			}
			lj.lines[l.ReadOrder] = l
			lj.seq++
			lj.lineSeq[l.ReadOrder] = lj.seq
		}
		s.mu.Unlock()
		s.poke()
		return nil
	})
}

// extractDone records the end of an extraction: complete (the source is saved, so the job
// finishes without the device or the debrid service), or a retry later with a growing wait
// (10 s to 5 min), or a failure for a file that can't be read.
func (s *Service) extractDone(lj *liveJob, err error) {
	now := s.d.Clock.Now()
	st, _, _ := s.current()
	s.mu.Lock()
	s.extractN--
	lj.extracting = false
	lj.extractCancel = nil
	if s.live[lj.job.ID] != lj {
		s.mu.Unlock()
		s.poke()
		return
	}
	var src SourceData
	save := false
	fail := ""
	// Progress (new lines in this reading) resets the count first, so a reading that brought
	// lines and then stopped never counts as one more failure in a row.
	if len(lj.lines) > lj.linesAtExtract {
		lj.extractFails, lj.netFails = 0, 0 // and the wait before the next retry is short again
	}
	switch {
	case err == nil && s.switchSuspiciousSource(lj, domain.SignsMode(st.Signs)):
		// A mislabelled signs track: the next candidate is read instead.
	case err == nil:
		lj.complete = true
		lj.extractFails, lj.netFails = 0, 0
		src = SourceData{Codec: lj.codec, Header: lj.header, Duration: lj.duration, Complete: true, Chapters: lj.chapters}
		for _, l := range lj.lines {
			src.Lines = append(src.Lines, l)
		}
		sort.Slice(src.Lines, func(i, j int) bool { return src.Lines[i].ReadOrder < src.Lines[j].ReadOrder })
		save = true
		total, done, fallback := lj.counts(lj.translatable(domain.SignsMode(st.Signs)))
		lj.job.LinesTotal, lj.job.LinesDone, lj.job.LinesFallback = total, done, fallback
	case errors.Is(err, ErrNoSubtitleIndex):
		fail = "this file has no index of its subtitles, and reading it whole is off (Settings → Translation)"
	case errors.Is(err, ErrSourceNotReady):
		// No retry loop on a track that has no lines yet: the OCR's "ready" event (with lines)
		// starts a new job (test-server run: two jobs retried an empty OCR track every few seconds).
		fail = "the image subtitles aren't recognised yet; the translation starts once they are"
	case errors.Is(err, ErrUnreadable):
		fail = "this file's subtitles can't be read"
	case errors.Is(err, context.Canceled):
	case errors.Is(err, ErrSourceFormat) && lj.extractFails+1 >= maxExtractFails && len(lj.lines) == 0:
		// The same format problem with nothing read at all: the file's subtitles can't be read.
		fail = "this file's subtitles can't be read"
	case errors.Is(err, ErrSourceFormat) && lj.extractFails+1 >= maxExtractFails:
		// A format problem keeps stopping the reading at the same place (no new lines for
		// maxExtractFails readings): finish the episode with the lines it has (a started job
		// always finishes, Adenda 2) instead of idling at 99 % forever. Link, HTTP and network
		// errors never get here: they are retried, with a growing wait, until they pass.
		lj.complete = true
		lj.extractFails = 0
		src = SourceData{Codec: lj.codec, Header: lj.header, Duration: lj.duration, Complete: true, Chapters: lj.chapters}
		for _, l := range lj.lines {
			src.Lines = append(src.Lines, l)
		}
		sort.Slice(src.Lines, func(i, j int) bool { return src.Lines[i].ReadOrder < src.Lines[j].ReadOrder })
		save = true
		total, done, fallback := lj.counts(lj.translatable(domain.SignsMode(st.Signs)))
		lj.job.LinesTotal, lj.job.LinesDone, lj.job.LinesFallback = total, done, fallback
		s.d.Log.Warn().Err(logging.RedactError(err)).Str("job", lj.job.ID).Int("lines", len(lj.lines)).
			Msg("subtranslate: some subtitle lines can't be read; finishing the episode with the rest")
	default:
		if errors.Is(err, ErrSourceFormat) {
			lj.extractFails++
		}
		lj.netFails++
		wait := 10 * time.Second << min(lj.netFails-1, 5)
		if wait > 5*time.Minute {
			wait = 5 * time.Minute
		}
		lj.retryAt = now.Add(wait)
		s.d.Log.Warn().Err(logging.RedactError(err)).Str("job", lj.job.ID).Dur("retryIn", wait).Msg("subtranslate: reading the subtitles failed, will retry")
	}
	if fail != "" {
		lj.job.Status, lj.job.Error, lj.job.FinishedAt = domain.JobFailed, fail, now
		delete(s.live, lj.job.ID)
		s.ended[lj.job.ID] = domain.JobFailed
	}
	job := lj.job
	total, done := lj.job.LinesTotal, lj.job.LinesDone
	finished := lj.complete && done == total && len(lj.inflight) == 0 && fail == ""
	s.mu.Unlock()
	if save {
		if err := s.d.Files.SaveSource(job.ID, src); err != nil {
			s.d.Log.Error().Err(err).Msg("subtranslate: could not save the source lines")
		}
	}
	s.persist(lj)
	s.sendStatus(lj, true)
	if finished {
		s.finishJob(lj)
	}
	s.poke()
}

// finishJob writes the finished file and closes the job.
func (s *Service) finishJob(lj *liveJob) {
	s.mu.Lock()
	if s.live[lj.job.ID] != lj {
		s.mu.Unlock()
		return
	}
	delete(s.live, lj.job.ID)
	s.ended[lj.job.ID] = domain.JobDone
	lines := make([]domain.Line, 0, len(lj.lines))
	for _, l := range lj.lines {
		if p, ok := lj.done[l.ReadOrder]; ok {
			if p.Fallback {
				l.Text = domain.GapLine(lj.codec, l.Text) // never a doubtful translation (A3.7)
			} else {
				l.Text = p.Text
			}
		}
		lines = append(lines, l)
	}
	now := s.d.Clock.Now()
	// The file is written before the job says "done": a save of this job from another goroutine
	// (the end of a chunk or of a reading, persist) must not publish "done" while the file is
	// still missing (a client asking for it in that window got "not found").
	job := lj.job
	codec, header := lj.codec, lj.header
	s.mu.Unlock()
	var data []byte
	ext := "srt"
	if domain.IsASSCodec(codec) {
		ext = "ass"
		name := job.SourceLang
		if l, err := s.langs.Resolve(job.SourceLang); err == nil {
			name = l.NativeName
		}
		data = domain.BuildASS(domain.TranslatedHeader(header, domain.HeaderInfo{Model: job.Model, SourceName: name, Date: now}), lines)
	} else {
		data = domain.BuildSRT(lines)
	}
	if err := s.d.Files.SaveResult(job.ID, ext, data); err != nil {
		s.d.Log.Error().Err(err).Msg("subtranslate: could not save the translated file")
	}
	s.mu.Lock()
	lj.job.Status, lj.job.FinishedAt, lj.job.UpdatedAt = domain.JobDone, now, now
	job = lj.job
	s.mu.Unlock()
	s.persist(lj)
	s.d.Log.Info().Str("job", job.ID).Int("media", job.MediaID).Int("episode", job.Episode).Str("source", job.SourceLang).
		Str("preset", job.Preset).Int("lines", job.LinesTotal).Int("fallback", job.LinesFallback).
		Dur("took", now.Sub(job.CreatedAt)).Msg("subtranslate: translation finished")
	s.sendStatus(lj, true)
}

// resume loads the unfinished jobs after a start: their done lines from the parts file and their
// source when it was saved (Adenda 2).
func (s *Service) resume(ctx context.Context) error {
	jobs, err := s.d.Store.ListJobs(ctx, JobFilter{Statuses: []domain.JobStatus{domain.JobQueued, domain.JobExtracting, domain.JobTranslating}})
	if err != nil {
		return err
	}
	var syncs []Job
	for _, j := range jobs {
		if j.Kind == KindSync {
			syncs = append(syncs, j) // timing corrections run again from the start
			continue
		}
		lj := s.loadLiveJob(ctx, j)
		lj.job.Status = domain.JobQueued
		s.mu.Lock()
		_, isLive := s.live[j.ID]
		if _, ended := s.ended[j.ID]; !isLive && !ended {
			s.live[j.ID] = lj
		}
		s.mu.Unlock()
	}
	s.pendingSyncs = syncs
	if len(jobs) > 0 {
		s.d.Log.Info().Int("jobs", len(jobs)).Msg("subtranslate: resuming unfinished translations")
	}
	return nil
}

// seqJump is how far a job's sequence number jumps when it is loaded again: lines that arrived
// after its last save got numbers that were never saved, and a device must never see a number
// go back (it would miss lines with /lines?since=).
const seqJump = 1 << 20

// loadLiveJob rebuilds a job's live state from its files and requests (a restart, a retry, or a
// job active in the database but not live): the source lines when they were saved, the lines
// already translated, who waits for it.
func (s *Service) loadLiveJob(ctx context.Context, j Job) *liveJob {
	lj := newLiveJob(j, s.d.Clock.Now())
	if src, ok, err := s.d.Files.LoadSource(j.ID); err == nil && ok {
		lj.codec, lj.header, lj.duration, lj.chapters, lj.complete = src.Codec, src.Header, src.Duration, src.Chapters, src.Complete
		lj.headerLoaded = true
		for _, l := range src.Lines {
			lj.lines[l.ReadOrder] = l
		}
	}
	if lj.codec == "" {
		lj.codec = j.SourceCodec
	}
	parts, _ := s.d.Files.LoadParts(j.ID)
	seq := j.Seq
	for _, p := range parts {
		lj.done[p.ReadOrder] = p
		lj.lineSeq[p.ReadOrder] = p.Seq
		if p.Seq > seq {
			seq = p.Seq
		}
	}
	lj.seq = seq + seqJump
	if reqs, err := s.d.Store.Requests(ctx, j.ID); err == nil {
		for _, r := range reqs {
			lj.reasons[r.Reason] = true
			lj.viewers[r.ClientID] = &liveViewer{profileID: r.ProfileID, position: r.Position, paused: r.Paused, watching: r.Watching, updated: r.UpdatedAt}
		}
	}
	return lj
}

// candidatesOf are the other translatable tracks of a file after the job's source.
func candidatesOf(tracks []domain.Track, j Job) []domain.Track {
	d := domain.Decide(tracks, domain.DecideOptions{TargetBase: lang.BaseKey(j.Target)})
	var out []domain.Track
	for _, t := range d.Candidates {
		if t.Number != j.SourceTrack {
			out = append(out, t)
		}
	}
	return out
}

// switchSuspiciousSource checks a fully read source (plan §4.1, step 4): a track with fewer than
// 40 dialogue lines in an episode longer than 15 minutes is a mislabelled signs track; when
// nothing is translated yet and another candidate exists, the job reads that one instead.
// Called with s.mu held.
func (s *Service) switchSuspiciousSource(lj *liveJob, signs domain.SignsMode) bool {
	if len(lj.candidates) == 0 || len(lj.done) > 0 || lj.duration <= 0 {
		return false
	}
	if !domain.SuspiciousSource(len(lj.translatable(signs)), 0, lj.duration.Minutes()) {
		return false
	}
	next := lj.candidates[0]
	lj.candidates = lj.candidates[1:]
	lang0 := lj.job.SourceLang
	if len(next.Languages) > 0 {
		lang0 = next.Languages[0]
	}
	s.d.Log.Info().Str("job", lj.job.ID).Int("from", lj.job.SourceTrack).Int("to", next.Number).Msg("subtranslate: the source looks like a signs track, using the next one")
	lj.job.SourceTrack, lj.job.SourceUID, lj.job.SourceCodec, lj.job.SourceLang = next.Number, next.UID, next.Codec, lang0
	lj.codec, lj.header = next.Codec, lj.headers[next.Number]
	lj.lines = map[int]domain.Line{}
	lj.lineSeq = map[int]int64{}
	lj.translator = nil
	// Chunks of the old track still in flight are dropped (their read orders belong to the new
	// track's lines now).
	lj.gen++
	for _, rc := range lj.chunks {
		rc.cancel()
	}
	lj.inflight = map[int]bool{}
	return true
}
