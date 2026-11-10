//go:build !nophotos

package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidoly-com/stow/internal/account"
	"github.com/tidoly-com/stow/internal/coupons"
	"github.com/tidoly-com/stow/internal/faces"
	"github.com/tidoly-com/stow/internal/immich"
	"github.com/tidoly-com/stow/internal/install"
	"github.com/tidoly-com/stow/internal/jobs"
	"github.com/tidoly-com/stow/internal/store"
	"github.com/tidoly-com/stow/internal/thumbs"
	"github.com/tidoly-com/stow/internal/web"
)

// The photo server: the Immich app's API, the photo work and the photo pages. A build without photos
// (-tags nophotos, #47) leaves this file out, and with it the Immich package and what it carries.

type photoServer struct {
	api                 *immich.Server
	st                  *store.Store
	runner              *jobs.Runner
	helper, helperLater *faces.Helper
	sface               install.Part
	closers             []func()
}

func newPhotoServer(s photoSetup) *photoServer {
	p := &photoServer{st: s.st, sface: sfaceModel(s.hidden)}
	// The face helper: ready now, or — ours, whose model is fetched on first start — once the model is here.
	if fields := command(s.faceHelper); len(fields) == 1 && strings.HasPrefix(filepath.Base(fields[0]), "stow-faces") {
		h := faces.New([]string{fields[0], "-models", filepath.Dir(p.sface.Path)})
		p.closers = append(p.closers, func() { h.Close() })
		if exists(p.sface.Path) {
			p.helper = h
		} else {
			p.helperLater = h
		}
	} else if len(fields) > 0 {
		p.helper = faces.New(fields)
		p.closers = append(p.closers, func() { p.helper.Close() })
	}
	var couponHelp *coupons.Helper
	if fields := command(s.couponHelper); len(fields) > 0 {
		couponHelp = coupons.New(fields)
		p.closers = append(p.closers, func() { couponHelp.Close() })
	}
	p.runner = jobs.NewRunner(s.st)
	p.api = immich.New(immich.Config{
		Faces: p.helper, FaceThreshold: s.faceThreshold, Coupons: couponHelp,
		Name: serverName(s.name), PublicURL: s.publicURL, HomeURL: s.homeURL, HomeKey: s.key, Link: immich.Link{Slug: s.slug},
		Linked:   s.linked,
		HTTPS:    s.https,
		JobKinds: []string{"metadata", "thumbnail"},
		Thumbs:   &thumbs.Maker{Dir: filepath.Join(s.hidden, "derived"), FFmpeg: findFFmpeg(s.ffmpeg)},
	}, s.st, s.lib, p.runner)
	return p
}

func (p *photoServer) close() {
	for i := len(p.closers) - 1; i >= 0; i-- {
		p.closers[i]()
	}
}

func (p *photoServer) accounts() *account.Accounts { return p.api.Accounts }
func (p *photoServer) handler() http.Handler       { return p.api }

// attach hands the web pages what the photos give them.
func (p *photoServer) attach(ctx context.Context, pages *web.Web) {
	api := p.api
	if err := api.LoadLocations(ctx); err != nil {
		log.Fatalf("storage: %v", err)
	}
	pages.FacesState, pages.SetFaces, pages.CouponDays, pages.SetCoupons = api.FacesState, api.SetFaces, api.CouponDays(), api.SetCoupons
	pages.ScreenshotsOn, pages.SetScreenshots, pages.Changed, pages.Events = api.ScreenshotsOn, api.SetScreenshots, api.Changed, api.WebEvents
	pages.LocationDir, pages.AddLocation = api.LocationDir, api.AddLocation
	pages.Links = web.LinkFuncs{On: api.LinksOn, Open: api.OpenLink, Unlock: api.UnlockLink, New: api.NewSharedLink, Address: api.LinkAddress, Hash: account.HashPassword}
	pages.AddFolder, pages.PauseFolder, pages.ScanFolder, pages.RemoveFolder, pages.FolderState = api.AddFolder, api.PauseFolder, api.ScanFolder, api.RemoveFolder, folderState(api)
	pages.Trash, pages.Restore, pages.Empty, pages.Days = api.Trash, api.Restore, api.EmptyTrash, immich.TrashDays
}

// serve puts the web pages under the photo server, and starts the photo work.
func (p *photoServer) serve(ctx context.Context, pages http.Handler, workers int) {
	api, runner, st := p.api, p.runner, p.st
	api.Pages(pages)
	runner.Handle("metadata", api.ReadMetadata)
	runner.Handle("place", api.NamePlace)
	runner.Handle("thumbnail", api.MakeThumbnail)
	runner.Handle(store.AskedKind, api.MakeFull)
	if p.helper != nil || p.helperLater != nil {
		runner.Handle("face", api.FindFaces)
	}
	if p.helper != nil {
		if n, err := api.QueueMissingFaces(ctx); err != nil {
			log.Printf("faces: %v", err)
		} else if n > 0 {
			log.Printf("faces: %d photos not looked at yet, queued", n)
		}
	}
	if p.helperLater != nil {
		api.WaitForFaces()
		go fetchFaceModel(ctx, p.sface, func() {
			if err := api.EnableFaces(ctx, p.helperLater); err != nil {
				log.Printf("faces: %v", err)
			}
			runner.Wake()
		})
	}
	runner.Handle("coupon", api.FindCoupon)
	if n, err := api.QueueMissingCoupons(ctx); err != nil {
		log.Printf("coupons: %v", err)
	} else if n > 0 {
		log.Printf("coupons: %d pictures not looked at yet, queued", n)
	}
	go func() { // photos read before a face repeated in one photo was taken as one
		if n, err := api.LookAgainAtRepeats(ctx); err != nil {
			log.Printf("faces: %v", err)
		} else if n > 0 {
			log.Printf("faces: %d photos with the same face more than once, looked at again", n)
		}
	}()
	go func() { // pictures read before screenshots were gathered, or while it was switched off
		if n, err := api.FileScreenshots(ctx); err != nil {
			log.Printf("screenshots: %v", err)
		} else if n > 0 {
			log.Printf("screenshots: %d put in the album", n)
		}
	}()
	if n, err := api.QueueUndated(ctx); err != nil {
		log.Printf("undated photos: %v", err)
	} else if n > 0 {
		log.Printf("undated photos: %d whose day can now be told, read again", n)
	}
	if n, err := api.QueueMissingThumbnails(ctx); err != nil {
		log.Printf("thumbnails: %v", err)
	} else if n > 0 {
		log.Printf("thumbnails: %d photos without small pictures, queued", n)
	}
	if n, err := st.QueueMissingPlaces(ctx); err != nil {
		log.Printf("places: %v", err)
	} else if n > 0 {
		log.Printf("places: %d photos with coordinates and no place name yet, queued", n)
	}
	go func() { // in the background: a large library must not keep the server from coming up
		if n, err := api.PairLivePhotos(ctx); err != nil {
			log.Printf("live photos: %v", err)
		} else if n > 0 {
			log.Printf("live photos: %d short videos put together with their photos", n)
		}
	}()
	go runner.Run(ctx, workers)
	api.ScanFolders(ctx) // in the background: folders that are only read, as they are now
}

// keep runs what the photos do now and then: the trash emptied after its days, the memories of the day.
func (p *photoServer) keep(ctx context.Context) {
	go p.api.PurgeTrash(ctx)
	go p.api.Remember(ctx)
}

// sfaceModel is the face helper's model that is not carried in the app — 37 MB — fetched into the hidden
// folder on first start (stow issue #10). OpenCV's, Apache-2.0, at the commit it last changed in.
func sfaceModel(hidden string) install.Part {
	return install.Part{
		Name:   "얼굴 모델 (SFace)",
		URL:    "https://media.githubusercontent.com/media/opencv/opencv_zoo/ba91a3b91d00d76e86540d4013f944bd6b514e39/models/face_recognition_sface/face_recognition_sface_2021dec.onnx",
		SHA256: "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79",
		Path:   filepath.Join(hidden, "models", "face_recognition_sface_2021dec.onnx"),
	}
}

// fetchFaceModel fetches the model, trying again every ten minutes while it cannot, then calls ready.
func fetchFaceModel(ctx context.Context, model install.Part, ready func()) {
	os.MkdirAll(filepath.Dir(model.Path), 0o755)
	for {
		log.Printf("faces: fetching %s", model.URL)
		var progress install.Progress
		install.Fetch(ctx, []install.Part{model}, &progress)
		if report := progress.Report(); report.Finished && report.Error == "" {
			log.Printf("faces: model in place")
			ready()
			return
		} else {
			log.Printf("faces: model not fetched: %s — again in ten minutes", report.Error)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Minute):
		}
	}
}

// folderState hands the web pages what the server knows of the latest look at a read-only folder.
func folderState(api *immich.Server) func(string) (web.FolderState, bool) {
	return func(id string) (web.FolderState, bool) {
		scan := api.FolderScan(id)
		if scan == nil {
			return web.FolderState{}, false
		}
		failure, _ := scan.Failure.Load().(string)
		return web.FolderState{Running: scan.Running.Load(), Seen: scan.Seen.Load(), Added: scan.Added.Load(), Same: scan.Same.Load(), Gone: scan.Gone.Load(),
			Total: scan.Total.Load(), Counted: scan.Counted.Load(), Failure: failure}, true
	}
}
