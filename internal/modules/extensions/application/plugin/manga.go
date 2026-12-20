package plugin

import (
	"context"
	"errors"
	"seanime/internal/manga"
	goja_bindings "seanime/internal/modules/extensions/application/gojabindings"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/shared/parking"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

type Manga struct {
	ctx       *AppContextImpl
	vm        *goja.Runtime
	logger    *zerolog.Logger
	ext       *extension.Extension
	scheduler *gojautil.Scheduler
}

func (a *AppContextImpl) BindMangaToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {
	m := &Manga{
		ctx:       a,
		vm:        vm,
		logger:    logger,
		ext:       ext,
		scheduler: scheduler,
	}

	mangaObj := vm.NewObject()

	// Get downloaded chapter containers
	_ = mangaObj.Set("getMangaEntry", m.getMangaEntry)
	_ = mangaObj.Set("getCollection", m.getCollection)
	// The manga reader (chapters, sources, downloads) is parked (internal/parked/manga): these
	// functions stay for plugins and throw.
	parked := func(goja.FunctionCall) goja.Value {
		goja_bindings.PanicThrowErrorString(vm, parking.Error("Manga reader").Error())
		return goja.Undefined()
	}
	for _, name := range []string{"getDownloadedChapters", "refreshChapters", "emptyCache", "getChapterContainer", "getProviders"} {
		_ = mangaObj.Set(name, parked)
	}
	_ = obj.Set("manga", mangaObj)
}

func (m *Manga) getCollection() (*manga.Collection, error) {
	anilistPlatformRef, foundAnilistPlatform := m.ctx.mods().anilistPlatformRef.Get()
	if !foundAnilistPlatform {
		return nil, errors.New("anilist platform not found")
	}

	mangaCollection, err := anilistPlatformRef.Get().GetMangaCollection(m.ctx.ProfileContext(), false)
	if err != nil {
		return nil, err
	}
	return manga.NewCollection(&manga.NewCollectionOptions{
		HookManager:     m.ctx.HookManager(),
		MangaCollection: mangaCollection,
		PlatformRef:     anilistPlatformRef,
	})
}

func (m *Manga) getMangaEntry(call goja.FunctionCall) goja.Value {
	promise, resolve, reject := m.vm.NewPromise()

	mediaId := call.Argument(0).ToInteger()

	if mediaId == 0 {
		_ = reject(goja_bindings.NewErrorString(m.vm, "invalid media id"))
		return m.vm.ToValue(promise)
	}

	anilistPlatformRef, ok := m.ctx.mods().anilistPlatformRef.Get()
	if !ok {
		_ = reject(goja_bindings.NewErrorString(m.vm, "anilist platform not found"))
		return m.vm.ToValue(promise)
	}

	fileCacher, ok := m.ctx.mods().fileCacher.Get()
	if !ok {
		_ = reject(goja_bindings.NewErrorString(m.vm, "filler manager not found"))
		return m.vm.ToValue(promise)
	}

	go func() {
		// Get the user's manga collection
		mangaCollection, err := anilistPlatformRef.Get().GetMangaCollection(m.ctx.ProfileContext(), false)
		if err != nil {
			m.scheduler.ScheduleAsync(func() error {
				_ = reject(m.vm.ToValue(err.Error()))
				return nil
			})
			return
		}

		if mangaCollection == nil {
			m.scheduler.ScheduleAsync(func() error {
				_ = reject(goja_bindings.NewErrorString(m.vm, "anilist collection not found"))
				return nil
			})
			return
		}

		// Create a new media entry
		entry, err := manga.NewEntry(context.Background(), &manga.NewEntryOptions{
			HookManager:     m.ctx.HookManager(),
			MediaId:         int(mediaId),
			Logger:          m.logger,
			FileCacher:      fileCacher,
			PlatformRef:     anilistPlatformRef,
			MangaCollection: mangaCollection,
		})
		if err != nil {
			m.scheduler.ScheduleAsync(func() error {
				_ = reject(goja_bindings.NewError(m.vm, err))
				return nil
			})
			return
		}

		m.scheduler.ScheduleAsync(func() error {
			_ = resolve(m.vm.ToValue(entry))
			return nil
		})
	}()

	return m.vm.ToValue(promise)
}
