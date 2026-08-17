package main

import (
	"fmt"
	"log"
	"net/http"

	"github.com/berk/dev-line/apps/api/internal/config"
	"github.com/berk/dev-line/apps/api/internal/cursor"
	"github.com/berk/dev-line/apps/api/internal/db"
	"github.com/berk/dev-line/apps/api/internal/jobs"
	"github.com/berk/dev-line/apps/api/internal/server"
	"github.com/berk/dev-line/apps/api/internal/workflow"
)

func main() {
	cfg := config.Load()
	store, err := db.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer store.Close()

	cursorClient := cursor.New(cfg)
	wf := workflow.New(store, cursorClient)
	runner := jobs.New(wf)
	handler := server.New(cfg, store, wf, cursorClient, runner)

	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Printf("dev-line api listening on http://localhost%s (cursorEnabled=%v)", addr, cursorClient.Enabled())
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}
