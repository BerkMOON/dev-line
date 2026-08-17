package workflow

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/berk/dev-line/apps/api/internal/cursor"
	"github.com/berk/dev-line/apps/api/internal/db"
	"github.com/berk/dev-line/apps/api/internal/models"
	"github.com/google/uuid"
)

type Service struct {
	store  *db.Store
	cursor *cursor.Client
}

func New(store *db.Store, cursorClient *cursor.Client) *Service {
	return &Service{store: store, cursor: cursorClient}
}

func (s *Service) log(projectID, typ, message string) {
	_ = s.store.AddEvent(models.Event{
		ID:        uuid.NewString(),
		ProjectID: projectID,
		Type:      typ,
		Message:   message,
		CreatedAt: time.Now().UTC(),
	})
}

func (s *Service) Create(req models.CreateProjectRequest) (*models.Project, error) {
	now := time.Now().UTC()
	p := models.Project{
		ID:               uuid.NewString(),
		Title:            strings.TrimSpace(req.Title),
		Requirement:      strings.TrimSpace(req.Requirement),
		RepoPath:         strings.TrimSpace(req.RepoPath),
		RepoURL:          strings.TrimSpace(req.RepoURL),
		StartingRef:      strings.TrimSpace(req.StartingRef),
		DeployScript:     strings.TrimSpace(req.DeployScript),
		ProdDeployScript: strings.TrimSpace(req.ProdDeployScript),
		Stage:            models.StageDraft,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if p.Title == "" || p.Requirement == "" {
		return nil, fmt.Errorf("title 和 requirement 必填")
	}
	if err := s.store.InsertProject(p); err != nil {
		return nil, err
	}
	msg := "创建产品需求"
	if !needsDeploy(p) {
		msg += "（无部署脚本，代码审核通过后直接完成）"
	}
	s.log(p.ID, "created", msg)
	return &p, nil
}

func needsDeploy(p models.Project) bool {
	return strings.TrimSpace(p.DeployScript) != "" || strings.TrimSpace(p.ProdDeployScript) != ""
}
func needsTestDeploy(p models.Project) bool { return strings.TrimSpace(p.DeployScript) != "" }
func needsProdDeploy(p models.Project) bool { return strings.TrimSpace(p.ProdDeployScript) != "" }

func (s *Service) AttachJobFlag(p *models.Project, running bool) {
	if p != nil {
		p.JobRunning = running
	}
}

// PrepareLaunch 把阶段切到 AI，创建 Cursor run，立刻落库（不等待）。
func (s *Service) PrepareLaunch(ctx context.Context, id, notes string) (*models.Project, cursor.LaunchHandle, cursor.RunOpts, error) {
	p, err := s.store.GetProject(id)
	if err != nil {
		return nil, cursor.LaunchHandle{}, cursor.RunOpts{}, err
	}
	if p == nil {
		return nil, cursor.LaunchHandle{}, cursor.RunOpts{}, fmt.Errorf("项目不存在")
	}

	stage, opts, err := s.buildOpts(p, notes)
	if err != nil {
		return nil, cursor.LaunchHandle{}, cursor.RunOpts{}, err
	}

	p.Stage = stage
	p.LastError = ""
	p.RunStatus = "STARTING"
	if err := s.store.UpdateProject(*p); err != nil {
		return nil, cursor.LaunchHandle{}, cursor.RunOpts{}, err
	}
	s.log(p.ID, "ai_start", "后台启动："+models.StageMetaMap[stage].Label)

	handle, err := s.cursor.Launch(ctx, *p, opts)
	if err != nil {
		p.LastError = err.Error()
		p.RunStatus = "ERROR"
		_ = s.store.UpdateProject(*p)
		s.log(p.ID, "ai_error", err.Error())
		return p, cursor.LaunchHandle{}, opts, err
	}

	p.AgentID = handle.AgentID
	p.AgentURL = handle.AgentURL
	p.RunID = handle.RunID
	p.RunStatus = handle.RunStatus
	_ = s.store.UpdateProject(*p)
	s.log(p.ID, "ai_launched", fmt.Sprintf("agent=%s run=%s %s", handle.AgentID, handle.RunID, handle.AgentURL))
	return p, handle, opts, nil
}

func (s *Service) buildOpts(p *models.Project, notes string) (models.Stage, cursor.RunOpts, error) {
	switch p.Stage {
	case models.StageDraft, models.StagePRDGenerating:
		return models.StagePRDGenerating, cursor.RunOpts{
			Task: "prd", Mode: "agent",
			Prompt: fmt.Sprintf(`你是资深产品经理。请根据需求输出完整中文 PRD（Markdown）。

标题：%s
需求：
%s
补充：%s

只输出 Markdown。`, p.Title, p.Requirement, notes),
		}, nil
	case models.StageTechGenerating:
		return models.StageTechGenerating, cursor.RunOpts{
			Task: "tech", Mode: "agent",
			Prompt: fmt.Sprintf(`你是资深架构师。基于 PRD 输出技术方案（中文 Markdown）。

仓库：%s
测试脚本：%s
生产脚本：%s

PRD：
%s

补充：%s

只输出 Markdown。`, p.RepoURL, p.DeployScript, p.ProdDeployScript, p.PRDMarkdown, notes),
		}, nil
	case models.StageCoding:
		return models.StageCoding, s.codeOpts(p, notes), nil
	case models.StageDeployingTest:
		return models.StageDeployingTest, cursor.RunOpts{
			Task: "deploy_test", NeedRepo: true, Mode: "agent",
			Prompt: fmt.Sprintf(`请执行测试部署脚本并回报日志。脚本：%s。补充：%s。只做部署。`, p.DeployScript, notes),
		}, nil
	case models.StageBugFixing:
		return models.StageBugFixing, cursor.RunOpts{
			Task: "bugfix", NeedRepo: true, AutoCreatePR: true, Mode: "agent",
			Prompt: fmt.Sprintf(`请在独立分支修复 Bug 并推送/开 PR。

验证备注：%s
补充：%s
PRD：%s
方案：%s`, p.VerifyNotes, notes, p.PRDMarkdown, p.TechMarkdown),
		}, nil
	case models.StageDeployingProd:
		return models.StageDeployingProd, cursor.RunOpts{
			Task: "deploy_prod", NeedRepo: true, Mode: "agent",
			Prompt: fmt.Sprintf(`请执行生产部署脚本：%s。补充：%s。`, p.ProdDeployScript, notes),
		}, nil
	default:
		return "", cursor.RunOpts{}, fmt.Errorf("当前阶段 %s 不是 AI 执行阶段", p.Stage)
	}
}

func (s *Service) codeOpts(p *models.Project, notes string) cursor.RunOpts {
	return cursor.RunOpts{
		Task:         "code",
		NeedRepo:     true,
		AutoCreatePR: true,
		Mode:         "agent",
		Prompt: fmt.Sprintf(`你是资深工程师。请按以下要求实现代码：

1. 从仓库默认分支新建工作分支（例如 cursor/...），不要直接推送到默认分支
2. 在该分支完成实现并提交、推送
3. 创建 Pull Request（若可）
4. 回复中明确给出：分支名、PR 链接（如有）、改动摘要

PRD：
%s

技术方案：
%s

补充：%s`, p.PRDMarkdown, p.TechMarkdown, notes),
	}
}

// ExecuteBackground：Prepare 已在调用方完成也可整段执行。这里完整：prepare+await+apply。
func (s *Service) ExecuteBackground(ctx context.Context, id, notes string) error {
	p, handle, opts, err := s.PrepareLaunch(ctx, id, notes)
	if err != nil {
		return err
	}
	return s.awaitAndApply(ctx, p, handle, opts.Task)
}

func (s *Service) AwaitLaunch(ctx context.Context, id string, handle cursor.LaunchHandle, task string) error {
	p, err := s.store.GetProject(id)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("项目不存在")
	}
	return s.awaitAndApply(ctx, p, handle, task)
}

func (s *Service) PrepareRerunCode(ctx context.Context, id, notes string) (*models.Project, cursor.LaunchHandle, error) {
	p, err := s.store.GetProject(id)
	if err != nil {
		return nil, cursor.LaunchHandle{}, err
	}
	if p == nil {
		return nil, cursor.LaunchHandle{}, fmt.Errorf("项目不存在")
	}
	switch p.Stage {
	case models.StageTechReview, models.StageCodeReview, models.StageCoding, models.StageDraft:
		p.Stage = models.StageCoding
	default:
		return nil, cursor.LaunchHandle{}, fmt.Errorf("当前阶段 %s 不能重跑写代码", p.Stage)
	}
	p.LastError = ""
	p.GitBranch = ""
	p.PrURL = ""
	p.BranchURL = ""
	p.RunStatus = "STARTING"
	_ = s.store.UpdateProject(*p)
	s.log(p.ID, "rerun", "重新生成代码")

	opts := s.codeOpts(p, notes)
	handle, err := s.cursor.Launch(ctx, *p, opts)
	if err != nil {
		p.LastError = err.Error()
		p.RunStatus = "ERROR"
		_ = s.store.UpdateProject(*p)
		return p, cursor.LaunchHandle{}, err
	}
	p.AgentID = handle.AgentID
	p.AgentURL = handle.AgentURL
	p.RunID = handle.RunID
	p.RunStatus = handle.RunStatus
	_ = s.store.UpdateProject(*p)
	s.log(p.ID, "ai_launched", fmt.Sprintf("重跑 agent=%s %s", handle.AgentID, handle.AgentURL))
	return p, handle, nil
}

func (s *Service) RerunCodeBackground(ctx context.Context, id, notes string) error {
	p, handle, err := s.PrepareRerunCode(ctx, id, notes)
	if err != nil {
		return err
	}
	return s.awaitAndApply(ctx, p, handle, "code")
}

func (s *Service) awaitAndApply(ctx context.Context, p *models.Project, handle cursor.LaunchHandle, task string) error {
	res, err := s.cursor.Await(ctx, handle, func(partial cursor.Result) {
		cur, _ := s.store.GetProject(p.ID)
		if cur == nil {
			return
		}
		cur.RunStatus = partial.RunStatus
		cur.AgentURL = partial.AgentURL
		if partial.GitBranch != "" {
			cur.GitBranch = partial.GitBranch
			cur.PrURL = partial.PrURL
			cur.BranchURL = partial.BranchURL
		}
		_ = s.store.UpdateProject(*cur)
	})
	cur, gerr := s.store.GetProject(p.ID)
	if gerr != nil || cur == nil {
		return fmt.Errorf("项目丢失: %v", gerr)
	}
	if err != nil {
		// 超时不回退阶段，保留 RUNNING 与链接，方便「同步进度」
		cur.LastError = err.Error()
		if res.RunStatus != "" {
			cur.RunStatus = res.RunStatus
		}
		cur.AgentID = res.AgentID
		cur.AgentURL = res.AgentURL
		cur.RunID = res.RunID
		_ = s.store.UpdateProject(*cur)
		s.log(cur.ID, "ai_error", err.Error())
		return err
	}
	return s.applySuccess(cur, res, task)
}

func (s *Service) applySuccess(p *models.Project, res cursor.Result, task string) error {
	p.AgentID = res.AgentID
	p.AgentURL = res.AgentURL
	p.RunID = res.RunID
	p.RunStatus = res.RunStatus
	p.LastError = ""
	if res.GitBranch != "" {
		p.GitBranch = res.GitBranch
		p.PrURL = res.PrURL
		p.BranchURL = res.BranchURL
	}

	switch task {
	case "prd":
		p.PRDMarkdown = res.Text
		p.Stage = models.StagePRDReview
	case "tech":
		p.TechMarkdown = res.Text
		p.Stage = models.StageTechReview
	case "code":
		p.CodeSummary = res.Text
		if res.PrURL != "" || res.BranchURL != "" {
			p.CodeSummary += "\n\n---\n"
			if res.GitBranch != "" {
				p.CodeSummary += "分支：" + res.GitBranch + "\n"
			}
			if res.PrURL != "" {
				p.CodeSummary += "PR：" + res.PrURL + "\n"
			}
			if res.BranchURL != "" {
				p.CodeSummary += "分支链接：" + res.BranchURL + "\n"
			}
		}
		p.Stage = models.StageCodeReview
	case "deploy_test":
		p.DeployLog = res.Text
		p.Stage = models.StageVerifying
	case "bugfix":
		p.CodeSummary = p.CodeSummary + "\n\n---\n## Bugfix\n" + res.Text
		p.Stage = models.StageCodeReview
	case "deploy_prod":
		p.DeployLog = p.DeployLog + "\n\n---\n## Production\n" + res.Text
		p.Stage = models.StageDone
	}
	if err := s.store.UpdateProject(*p); err != nil {
		return err
	}
	msg := "AI 完成 → " + models.StageMetaMap[p.Stage].Label
	if p.PrURL != "" {
		msg += " | PR " + p.PrURL
	} else if p.BranchURL != "" {
		msg += " | " + p.BranchURL
	}
	s.log(p.ID, "ai_done", msg)
	return nil
}

// SyncCursor 拉取 Cursor 当前 run 状态；若已结束则推进流水线。
func (s *Service) SyncCursor(ctx context.Context, id string) (*models.Project, error) {
	p, err := s.store.GetProject(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, fmt.Errorf("项目不存在")
	}
	if p.AgentID == "" || p.RunID == "" {
		return nil, fmt.Errorf("没有可同步的 Cursor run，请重新执行或重跑代码")
	}

	res, err := s.cursor.FetchRun(ctx, p.AgentID, p.RunID, p.AgentURL)
	if err != nil {
		return nil, err
	}
	p.RunStatus = res.RunStatus
	p.AgentURL = res.AgentURL
	if res.GitBranch != "" {
		p.GitBranch = res.GitBranch
		p.PrURL = res.PrURL
		p.BranchURL = res.BranchURL
	}

	st := strings.ToUpper(res.RunStatus)
	if st == "FINISHED" || st == "DONE" || st == "COMPLETED" {
		task := taskFromStage(p.Stage)
		if task == "" {
			// 已在审核态但 run 刚完成（超时后卡在 coding）
			task = "code"
			if p.Stage == models.StagePRDGenerating {
				task = "prd"
			} else if p.Stage == models.StageTechGenerating {
				task = "tech"
			}
		}
		p.LastError = ""
		if err := s.applySuccess(p, res, task); err != nil {
			return nil, err
		}
		s.log(p.ID, "sync", "同步 Cursor：任务已完成并写入结果")
		return s.store.GetProject(id)
	}
	if st == "ERROR" || st == "FAILED" || st == "CANCELLED" || st == "EXPIRED" {
		p.LastError = "Cursor run " + res.RunStatus + ": " + res.Text
		_ = s.store.UpdateProject(*p)
		s.log(p.ID, "sync", p.LastError)
		return p, nil
	}

	_ = s.store.UpdateProject(*p)
	s.log(p.ID, "sync", "Cursor 仍在运行："+res.RunStatus)
	return p, nil
}

func taskFromStage(stage models.Stage) string {
	switch stage {
	case models.StagePRDGenerating:
		return "prd"
	case models.StageTechGenerating:
		return "tech"
	case models.StageCoding:
		return "code"
	case models.StageDeployingTest:
		return "deploy_test"
	case models.StageBugFixing:
		return "bugfix"
	case models.StageDeployingProd:
		return "deploy_prod"
	default:
		return ""
	}
}

func (s *Service) Review(id string, req models.ReviewRequest) (*models.Project, error) {
	p, err := s.store.GetProject(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, fmt.Errorf("项目不存在")
	}
	decision := strings.ToLower(strings.TrimSpace(req.Decision))
	comment := strings.TrimSpace(req.Comment)

	switch p.Stage {
	case models.StagePRDReview:
		if decision == "approve" {
			p.Stage = models.StageTechGenerating
			s.log(p.ID, "review", "PRD 审核通过"+suffix(comment))
		} else if decision == "reject" {
			p.Stage = models.StageDraft
			s.log(p.ID, "review", "PRD 驳回"+suffix(comment))
		} else {
			return nil, fmt.Errorf("decision 需为 approve 或 reject")
		}
	case models.StageTechReview:
		if decision == "approve" {
			p.Stage = models.StageCoding
			s.log(p.ID, "review", "技术方案审核通过"+suffix(comment))
		} else if decision == "reject" {
			p.Stage = models.StagePRDReview
			s.log(p.ID, "review", "技术方案驳回"+suffix(comment))
		} else {
			return nil, fmt.Errorf("decision 需为 approve 或 reject")
		}
	case models.StageCodeReview:
		if decision == "approve" {
			if needsTestDeploy(*p) {
				p.Stage = models.StageDeployingTest
				s.log(p.ID, "review", "代码审核通过，进入测试部署"+suffix(comment))
			} else if needsProdDeploy(*p) {
				p.Stage = models.StageDeployingProd
				s.log(p.ID, "review", "代码审核通过，进入生产部署"+suffix(comment))
			} else {
				p.Stage = models.StageDone
				s.log(p.ID, "review", "代码审核通过，无部署，流程结束"+suffix(comment))
			}
		} else if decision == "reject" {
			p.Stage = models.StageCoding
			s.log(p.ID, "review", "代码驳回，重新开发"+suffix(comment))
		} else {
			return nil, fmt.Errorf("decision 需为 approve 或 reject")
		}
	default:
		return nil, fmt.Errorf("当前阶段 %s 不可审核", p.Stage)
	}
	p.LastError = ""
	if err := s.store.UpdateProject(*p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) Verify(id string, req models.VerifyRequest) (*models.Project, error) {
	p, err := s.store.GetProject(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, fmt.Errorf("项目不存在")
	}
	if p.Stage != models.StageVerifying {
		return nil, fmt.Errorf("当前阶段不是验证")
	}
	p.VerifyNotes = strings.TrimSpace(req.Notes)
	if req.Passed {
		if needsProdDeploy(*p) {
			p.Stage = models.StageDeployingProd
			s.log(p.ID, "verify", "验证通过，准备上线"+suffix(req.Notes))
		} else {
			p.Stage = models.StageDone
			s.log(p.ID, "verify", "验证通过，流程结束"+suffix(req.Notes))
		}
	} else {
		if strings.TrimSpace(req.BugDesc) != "" {
			p.VerifyNotes = strings.TrimSpace(req.Notes) + "\n\nBug: " + strings.TrimSpace(req.BugDesc)
		}
		p.Stage = models.StageBugFixing
		s.log(p.ID, "verify", "验证未通过，进入 Bug 修复"+suffix(req.BugDesc))
	}
	p.LastError = ""
	if err := s.store.UpdateProject(*p); err != nil {
		return nil, err
	}
	return p, nil
}

func suffix(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return "：" + s
}
