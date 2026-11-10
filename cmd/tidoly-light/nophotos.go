//go:build nophotos

package main

import (
	"context"
	"log"
	"net/http"

	"github.com/tidoly-com/stow/internal/account"
	"github.com/tidoly-com/stow/internal/web"
)

// A build without photos (-tags nophotos, #47): no Immich API, no photo work — the Immich package, with the
// answers it carries, is not in the program. It stands on the accounts alone, as a build that sets alone does.

func init() { alone = true }

type photoServer struct{}

func newPhotoServer(photoSetup) *photoServer {
	log.Fatal("this build has no photos")
	return nil
}

func (*photoServer) close()                                   {}
func (*photoServer) accounts() *account.Accounts              { return nil }
func (*photoServer) handler() http.Handler                    { return nil }
func (*photoServer) attach(context.Context, *web.Web)         {}
func (*photoServer) serve(context.Context, http.Handler, int) {}
func (*photoServer) keep(context.Context)                     {}
