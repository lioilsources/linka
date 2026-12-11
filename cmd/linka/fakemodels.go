package main

import (
	"context"
	"flag"
	"log/slog"
	"net"
	"net/http"

	"linka/internal/fakemodels"
)

// cmdFakeModels serves deterministic fake model endpoints (dev without the GPU window).
// Point a linka.local.yaml at http://127.0.0.1:18900/v1 for llm, embed and asr.
func cmdFakeModels(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("fakemodels", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:18900", "listen address")
	fs.Parse(args)
	hs := &http.Server{Addr: *listen, Handler: fakemodels.Handler(), BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() { <-ctx.Done(); hs.Close() }()
	slog.Info("fake models", "listen", *listen)
	if err := hs.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
