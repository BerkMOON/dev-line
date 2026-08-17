package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/berk/dev-line/apps/api/internal/config"
	"github.com/berk/dev-line/apps/api/internal/cursor"
	"github.com/berk/dev-line/apps/api/internal/db"
	"github.com/berk/dev-line/apps/api/internal/jobs"
	"github.com/berk/dev-line/apps/api/internal/models"
	"github.com/berk/dev-line/apps/api/internal/workflow"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

type API struct {
	cfg      config.Config
	store    *db.Store
	workflow *workflow.Service
	cursor   *cursor.Client
	jobs     *jobs.Runner
}

func New(cfg config.Config, store *db.Store, wf *workflow.Service, cursorClient *cursor.Client, runner *jobs.Runner) http.Handler {
	api := &API{cfg: cfg, store: store, workflow: wf, cursor: cursorClient, jobs: runner}
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	// run 接口已改为后台任务，短超时即可；同步 Cursor 可能稍慢
	r.Use(middleware.Timeout(2 * time.Minute))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:5173", "http://127.0.0.1:5173"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	r.Get("/api/health", api.health)
	r.Get("/api/meta", api.meta)
	r.Get("/api/projects", api.listProjects)
	r.Post("/api/projects", api.createProject)
	r.Get("/api/projects/{id}", api.getProject)
	r.Delete("/api/projects/{id}", api.deleteProject)
	r.Get("/api/projects/{id}/events", api.listEvents)
	r.Post("/api/projects/{id}/run", api.runAI)
	r.Post("/api/projects/{id}/rerun-code", api.rerunCode)
	r.Post("/api/projects/{id}/sync", api.syncCursor)
	r.Post("/api/projects/{id}/review", api.review)
	r.Post("/api/projects/{id}/verify", api.verify)

	return r
}

func (a *API) withJobFlag(p *models.Project) *models.Project {
	if p != nil {
		a.workflow.AttachJobFlag(p, a.jobs.IsRunning(p.ID))
	}
	return p
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	cursorOK := false
	cursorErr := ""
	enabled := a.cursor.Enabled()
	if enabled {
		if err := a.cursor.Probe(r.Context()); err != nil {
			cursorErr = err.Error()
		} else {
			cursorOK = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"mockAI":    !enabled,
		"cursorOK":  cursorOK,
		"cursorErr": cursorErr,
	})
}

func (a *API) meta(w http.ResponseWriter, _ *http.Request) {
	type stageItem struct {
		ID    models.Stage `json:"id"`
		Label string       `json:"label"`
		Kind  string       `json:"kind"`
	}
	items := make([]stageItem, 0, len(models.PipelineOrder))
	for _, id := range models.PipelineOrder {
		m := models.StageMetaMap[id]
		items = append(items, stageItem{ID: id, Label: m.Label, Kind: m.Kind})
	}
	enabled := a.cursor.Enabled()
	writeJSON(w, http.StatusOK, map[string]any{
		"stages":   items,
		"mockAI":   !enabled,
		"cursorOn": enabled,
	})
}

func (a *API) listProjects(w http.ResponseWriter, _ *http.Request) {
	list, err := a.store.ListProjects()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if list == nil {
		list = []models.Project{}
	}
	for i := range list {
		list[i].JobRunning = a.jobs.IsRunning(list[i].ID)
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) createProject(w http.ResponseWriter, r *http.Request) {
	var req models.CreateProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := a.workflow.Create(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (a *API) getProject(w http.ResponseWriter, r *http.Request) {
	p, err := a.store.GetProject(chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if p == nil {
		writeErr(w, http.StatusNotFound, errNotFound)
		return
	}
	writeJSON(w, http.StatusOK, a.withJobFlag(p))
}

func (a *API) deleteProject(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteProject(chi.URLParam(r, "id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListEvents(chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if list == nil {
		list = []models.Event{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) runAI(w http.ResponseWriter, r *http.Request) {
	var req models.RunRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	id := chi.URLParam(r, "id")
	p, err := a.jobs.Start(r.Context(), id, req.Notes)
	if err != nil {
		status := http.StatusBadRequest
		if jobs.IsAlreadyRunning(err) {
			status = http.StatusConflict
		}
		if p != nil {
			writeJSON(w, status, map[string]any{"error": err.Error(), "project": a.withJobFlag(p)})
			return
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, http.StatusAccepted, a.withJobFlag(p))
}

func (a *API) rerunCode(w http.ResponseWriter, r *http.Request) {
	var req models.RerunRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	id := chi.URLParam(r, "id")
	p, err := a.jobs.StartRerunCode(r.Context(), id, req.Notes)
	if err != nil {
		status := http.StatusBadRequest
		if jobs.IsAlreadyRunning(err) {
			status = http.StatusConflict
		}
		if p != nil {
			writeJSON(w, status, map[string]any{"error": err.Error(), "project": a.withJobFlag(p)})
			return
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, http.StatusAccepted, a.withJobFlag(p))
}

func (a *API) syncCursor(w http.ResponseWriter, r *http.Request) {
	p, err := a.workflow.SyncCursor(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.withJobFlag(p))
}

func (a *API) review(w http.ResponseWriter, r *http.Request) {
	var req models.ReviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := a.workflow.Review(chi.URLParam(r, "id"), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.withJobFlag(p))
}

func (a *API) verify(w http.ResponseWriter, r *http.Request) {
	var req models.VerifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := a.workflow.Verify(chi.URLParam(r, "id"), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.withJobFlag(p))
}

var errNotFound = &apiError{msg: "not found"}

type apiError struct{ msg string }

func (e *apiError) Error() string { return e.msg }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
