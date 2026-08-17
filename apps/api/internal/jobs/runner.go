package jobs

import (
	"context"
	"log"
	"sync"

	"github.com/berk/dev-line/apps/api/internal/models"
	"github.com/berk/dev-line/apps/api/internal/workflow"
)

type Runner struct {
	wf      *workflow.Service
	mu      sync.Mutex
	running map[string]bool
}

func New(wf *workflow.Service) *Runner {
	return &Runner{wf: wf, running: map[string]bool{}}
}

func (r *Runner) IsRunning(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running[id]
}

func (r *Runner) mark(id string, on bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if on {
		if r.running[id] {
			return false
		}
		r.running[id] = true
		return true
	}
	delete(r.running, id)
	return true
}

// Start：同步创建 Cursor run（立刻有 agent 链接），异步等待完成写库。
func (r *Runner) Start(ctx context.Context, projectID, notes string) (*models.Project, error) {
	if !r.mark(projectID, true) {
		return nil, errAlreadyRunning
	}
	p, handle, opts, err := r.wf.PrepareLaunch(ctx, projectID, notes)
	if err != nil {
		r.mark(projectID, false)
		return p, err
	}
	r.wf.AttachJobFlag(p, true)
	go func() {
		defer r.mark(projectID, false)
		if err := r.wf.AwaitLaunch(context.Background(), projectID, handle, opts.Task); err != nil {
			log.Printf("job %s await failed: %v", projectID, err)
		}
	}()
	return p, nil
}

func (r *Runner) StartRerunCode(ctx context.Context, projectID, notes string) (*models.Project, error) {
	if !r.mark(projectID, true) {
		return nil, errAlreadyRunning
	}
	p, handle, err := r.wf.PrepareRerunCode(ctx, projectID, notes)
	if err != nil {
		r.mark(projectID, false)
		return p, err
	}
	r.wf.AttachJobFlag(p, true)
	go func() {
		defer r.mark(projectID, false)
		if err := r.wf.AwaitLaunch(context.Background(), projectID, handle, "code"); err != nil {
			log.Printf("rerun %s await failed: %v", projectID, err)
		}
	}()
	return p, nil
}

var errAlreadyRunning = &jobError{msg: "该项目已有 AI 任务在后台运行"}

type jobError struct{ msg string }

func (e *jobError) Error() string { return e.msg }

func IsAlreadyRunning(err error) bool {
	_, ok := err.(*jobError)
	return ok
}
