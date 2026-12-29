package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/pprof"

	"golang.org/x/sync/errgroup"
)

func servePprof(ctx context.Context, g *errgroup.Group, addr string) {
	srv := &http.Server{Addr: addr, Handler: pprofHandler()}

	g.Go(func() error {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("pprof server: %w", err)
		}

		return nil
	})

	g.Go(func() error {
		<-ctx.Done()

		return srv.Close()
	})
}

func pprofHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", http.NotFound)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	return mux
}
