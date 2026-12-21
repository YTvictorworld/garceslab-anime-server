// Command fakellm runs a fake OpenAI-compatible language model for local
// development of the subtitle translation: it answers /v1/chat/completions with a
// deterministic "translation" (Spanish-looking words, tags, numbers and names kept), so the
// whole flow runs without a GPU. Never use it on a real server.
//
//	go run ./internal/modules/subtranslate/tools/fakellm -listen 127.0.0.1:8089 -delay 300ms
//
// then set the translation server URL to http://127.0.0.1:8089/v1.
package main

import (
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"seanime/internal/modules/subtranslate/infrastructure/llm"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8089", "address to listen on")
	delay := flag.Duration("delay", 0, "delay of every answer (to see the progress)")
	models := flag.String("models", "equilibrado,calidad", "comma-separated model names to announce")
	flag.Parse()
	srv := &http.Server{Addr: *listen, Handler: llm.FakeServer(strings.Split(*models, ","), *delay), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("fake translation model on http://%s/v1 (not a real model)", *listen)
	log.Fatal(srv.ListenAndServe())
}
