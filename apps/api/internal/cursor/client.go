package cursor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/berk/dev-line/apps/api/internal/config"
	"github.com/berk/dev-line/apps/api/internal/models"
)

type Client struct {
	cfg  config.Config
	http *http.Client
}

type Result struct {
	Text      string
	AgentID   string
	RunID     string
	AgentURL  string
	RunStatus string
	GitBranch string
	PrURL     string
	BranchURL string
	RawLog    string
}

type LaunchHandle struct {
	AgentID   string
	RunID     string
	AgentURL  string
	RunStatus string
	MockTask  string // non-empty => mock await
	MockProj  models.Project
}

type RunOpts struct {
	Task         string
	Prompt       string
	NeedRepo     bool
	AutoCreatePR bool
	Mode         string
}

func New(cfg config.Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout: 2 * time.Minute, // per HTTP call; polling uses many calls
		},
	}
}

func (c *Client) Enabled() bool {
	return !c.cfg.MockAI && c.cfg.CursorAPIKey != ""
}

func (c *Client) Probe(ctx context.Context) error {
	if !c.Enabled() {
		return fmt.Errorf("未启用真实 Cursor：请设置 MOCK_AI=false 且填写 CURSOR_API_KEY")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.CursorAPIBase+"/v1/models", nil)
	if err != nil {
		return err
	}
	c.auth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("cursor auth/models %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) auth(req *http.Request) {
	req.SetBasicAuth(c.cfg.CursorAPIKey, "")
}

// Launch 只负责创建 Agent/Run，立刻返回（不等待完成）。
func (c *Client) Launch(ctx context.Context, project models.Project, opts RunOpts) (LaunchHandle, error) {
	if !c.Enabled() {
		return LaunchHandle{
			AgentID:   "mock-agent",
			RunID:     "mock-run",
			AgentURL:  "",
			RunStatus: "RUNNING",
			MockTask:  opts.Task,
			MockProj:  project,
		}, nil
	}
	if opts.NeedRepo && strings.TrimSpace(project.RepoURL) == "" {
		return LaunchHandle{}, fmt.Errorf("该阶段需要仓库：请填写 repoUrl")
	}
	mode := opts.Mode
	if mode == "" {
		mode = "agent"
	}

	// 写代码始终新建带仓库的 Agent，避免续上 no-repo 文档会话。
	reuse := false
	if project.AgentID != "" && strings.HasPrefix(project.AgentID, "bc-") {
		switch opts.Task {
		case "bugfix", "deploy_test", "deploy_prod":
			reuse = true
		case "prd", "tech":
			reuse = !opts.NeedRepo
		}
	}

	var (
		agentID, runID, agentURL, status string
	)

	if reuse {
		fr, err := c.createFollowUp(ctx, project.AgentID, opts.Prompt, mode)
		if err == nil && fr.ID != "" {
			agentID = project.AgentID
			runID = fr.ID
			status = fr.Status
			if status == "" {
				status = "RUNNING"
			}
			agentURL = "https://cursor.com/agents/" + agentID
		} else {
			reuse = false
		}
	}

	if !reuse {
		created, body, err := c.createAgent(ctx, project, opts, mode)
		if err != nil {
			return LaunchHandle{}, err
		}
		agentID = created.Agent.ID
		runID = created.Run.ID
		if runID == "" {
			runID = created.Agent.LatestRunID
		}
		status = created.Run.Status
		if status == "" {
			status = "CREATING"
		}
		agentURL = created.Agent.URL
		if agentURL == "" && agentID != "" {
			agentURL = "https://cursor.com/agents/" + agentID
		}
		if agentID == "" || runID == "" {
			return LaunchHandle{}, fmt.Errorf("cursor api missing ids: %s", string(body))
		}
	}

	return LaunchHandle{
		AgentID:   agentID,
		RunID:     runID,
		AgentURL:  agentURL,
		RunStatus: status,
	}, nil
}

// Await 轮询到终态。后台任务请用 context.Background()，刷新页面不会取消。
func (c *Client) Await(ctx context.Context, h LaunchHandle, onProgress func(Result)) (Result, error) {
	if h.MockTask != "" {
		time.Sleep(800 * time.Millisecond)
		res := c.mockResult(h.MockProj, h.MockTask)
		res.RunStatus = "FINISHED"
		if onProgress != nil {
			onProgress(res)
		}
		return res, nil
	}

	deadline := time.Now().Add(60 * time.Minute)
	var last Result
	last.AgentID = h.AgentID
	last.RunID = h.RunID
	last.AgentURL = h.AgentURL

	for {
		if time.Now().After(deadline) {
			last.RunStatus = "RUNNING"
			return last, fmt.Errorf("等待 Cursor run 超时（仍可能在云端运行）：agent=%s run=%s status=%s", h.AgentID, h.RunID, last.RunStatus)
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		default:
		}

		run, err := c.getRun(ctx, h.AgentID, h.RunID)
		if err != nil {
			return last, err
		}
		last = resultFromRun(h, run)
		if onProgress != nil {
			onProgress(last)
		}

		st := strings.ToUpper(run.Status)
		switch st {
		case "FINISHED", "DONE", "COMPLETED":
			return last, nil
		case "ERROR", "FAILED", "CANCELLED", "EXPIRED":
			return last, fmt.Errorf("cursor run %s: %s", st, last.Text)
		}

		timer := time.NewTimer(4 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return last, ctx.Err()
		case <-timer.C:
		}
	}
}

// FetchRun 单次查询，用于「同步进度」
func (c *Client) FetchRun(ctx context.Context, agentID, runID, agentURL string) (Result, error) {
	if strings.HasPrefix(agentID, "mock") {
		return Result{AgentID: agentID, RunID: runID, RunStatus: "FINISHED", Text: "mock"}, nil
	}
	run, err := c.getRun(ctx, agentID, runID)
	if err != nil {
		return Result{}, err
	}
	h := LaunchHandle{AgentID: agentID, RunID: runID, AgentURL: agentURL}
	if h.AgentURL == "" && agentID != "" {
		h.AgentURL = "https://cursor.com/agents/" + agentID
	}
	return resultFromRun(h, run), nil
}

func resultFromRun(h LaunchHandle, run runResponse) Result {
	text := strings.TrimSpace(run.Result)
	if text == "" {
		text = strings.TrimSpace(run.Summary)
	}
	branch, pr, branchURL := extractGit(run)
	if text == "" {
		text = fmt.Sprintf("status=%s", run.Status)
	}
	agentURL := h.AgentURL
	if agentURL == "" && h.AgentID != "" {
		agentURL = "https://cursor.com/agents/" + h.AgentID
	}
	return Result{
		Text:      text,
		AgentID:   h.AgentID,
		RunID:     h.RunID,
		AgentURL:  agentURL,
		RunStatus: run.Status,
		GitBranch: branch,
		PrURL:     pr,
		BranchURL: branchURL,
	}
}

func extractGit(run runResponse) (branch, prURL, branchURL string) {
	if len(run.Git.Branches) == 0 {
		return "", "", ""
	}
	b := run.Git.Branches[0]
	branch = b.Branch
	prURL = b.PrURL
	repo := b.RepoURL
	if repo != "" && !strings.HasPrefix(repo, "http") {
		repo = "https://" + repo
	}
	if branch != "" && repo != "" {
		branchURL = strings.TrimSuffix(repo, "/") + "/tree/" + branch
	}
	return branch, prURL, branchURL
}

func (c *Client) mockResult(project models.Project, task string) Result {
	switch task {
	case "prd":
		return Result{
			Text: fmt.Sprintf("# PRD：%s\n\n## 背景\n%s\n\n> Mock\n", project.Title, project.Requirement),
			AgentID: "mock-agent", RunID: "mock-run", RunStatus: "FINISHED",
		}
	case "tech":
		return Result{
			Text: fmt.Sprintf("# 技术方案：%s\n\n仓库：%s\n\n> Mock\n", project.Title, nonempty(project.RepoURL, project.RepoPath)),
			AgentID: "mock-agent", RunID: "mock-run", RunStatus: "FINISHED",
		}
	case "code":
		return Result{
			Text: "已完成代码实现（Mock），请到 Git 分支查看。",
			AgentID: "mock-agent", RunID: "mock-run", RunStatus: "FINISHED",
			GitBranch: "cursor/mock-feature",
			BranchURL: "https://github.com/example/repo/tree/cursor/mock-feature",
			PrURL:     "https://github.com/example/repo/pull/1",
		}
	case "deploy_test":
		return Result{Text: "[Mock] deploy test ok", AgentID: "mock-agent", RunID: "mock-run", RunStatus: "FINISHED"}
	case "bugfix":
		return Result{Text: "Bug 已修复（Mock）", AgentID: "mock-agent", RunID: "mock-run", RunStatus: "FINISHED"}
	case "deploy_prod":
		return Result{Text: "[Mock] prod deploy ok", AgentID: "mock-agent", RunID: "mock-run", RunStatus: "FINISHED"}
	default:
		return Result{Text: "ok", AgentID: "mock-agent", RunID: "mock-run", RunStatus: "FINISHED"}
	}
}

func nonempty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

type createAgentRequest struct {
	Prompt              promptBody `json:"prompt"`
	Model               *modelBody `json:"model,omitempty"`
	Name                string     `json:"name,omitempty"`
	Repos               []repoBody `json:"repos,omitempty"`
	AutoCreatePR        bool       `json:"autoCreatePR,omitempty"`
	SkipReviewerRequest bool       `json:"skipReviewerRequest,omitempty"`
	Mode                string     `json:"mode,omitempty"`
}

type followUpRequest struct {
	Prompt promptBody `json:"prompt"`
	Model  *modelBody `json:"model,omitempty"`
	Mode   string     `json:"mode,omitempty"`
}

type promptBody struct {
	Text string `json:"text"`
}

type modelBody struct {
	ID string `json:"id"`
}

type repoBody struct {
	URL         string `json:"url"`
	StartingRef string `json:"startingRef,omitempty"`
}

type createAgentResponse struct {
	Agent struct {
		ID          string `json:"id"`
		URL         string `json:"url"`
		LatestRunID string `json:"latestRunId"`
		Status      string `json:"status"`
	} `json:"agent"`
	Run struct {
		ID      string `json:"id"`
		AgentID string `json:"agentId"`
		Status  string `json:"status"`
	} `json:"run"`
}

type runResponse struct {
	ID      string `json:"id"`
	AgentID string `json:"agentId"`
	Status  string `json:"status"`
	Result  string `json:"result"`
	Summary string `json:"summary"`
	Git     struct {
		Branches []struct {
			RepoURL string `json:"repoUrl"`
			Branch  string `json:"branch"`
			PrURL   string `json:"prUrl"`
		} `json:"branches"`
	} `json:"git"`
}

func (c *Client) createAgent(ctx context.Context, project models.Project, opts RunOpts, mode string) (createAgentResponse, []byte, error) {
	var out createAgentResponse
	reqBody := createAgentRequest{
		Prompt: promptBody{Text: opts.Prompt},
		Name:   truncate(fmt.Sprintf("DevLine/%s/%s", opts.Task, project.Title), 100),
		Mode:   mode,
	}
	if c.cfg.CursorModel != "" && c.cfg.CursorModel != "auto" && c.cfg.CursorModel != "default" {
		reqBody.Model = &modelBody{ID: c.cfg.CursorModel}
	} else if c.cfg.CursorModel == "auto" || c.cfg.CursorModel == "default" {
		reqBody.Model = &modelBody{ID: "default"}
	}
	if opts.NeedRepo {
		repoURL, err := normalizeRepoURL(project.RepoURL)
		if err != nil {
			return out, nil, err
		}
		repo := repoBody{URL: repoURL}
		// 不写死 main：空则省略 startingRef，让 Cursor 用仓库默认分支
		if ref := strings.TrimSpace(project.StartingRef); ref != "" {
			repo.StartingRef = ref
		}
		reqBody.Repos = []repoBody{repo}
		reqBody.AutoCreatePR = opts.AutoCreatePR
		if opts.AutoCreatePR {
			reqBody.SkipReviewerRequest = true
		}
	}

	payload, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.CursorAPIBase+"/v1/agents", bytes.NewReader(payload))
	if err != nil {
		return out, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.auth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return out, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return out, body, fmt.Errorf("cursor create agent %d: %s", resp.StatusCode, string(body))
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return out, body, err
	}
	return out, body, nil
}

func (c *Client) createFollowUp(ctx context.Context, agentID, prompt, mode string) (runResponse, error) {
	var out runResponse
	payload, _ := json.Marshal(followUpRequest{
		Prompt: promptBody{Text: prompt},
		Mode:   mode,
		Model:  &modelBody{ID: mapModel(c.cfg.CursorModel)},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.CursorAPIBase+"/v1/agents/"+agentID+"/runs", bytes.NewReader(payload))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.auth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return out, fmt.Errorf("cursor follow-up %d: %s", resp.StatusCode, string(body))
	}
	var wrapped struct {
		Run runResponse `json:"run"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Run.ID != "" {
		return wrapped.Run, nil
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return out, err
	}
	return out, nil
}

func mapModel(m string) string {
	if m == "" || m == "auto" {
		return "default"
	}
	return m
}

func (c *Client) getRun(ctx context.Context, agentID, runID string) (runResponse, error) {
	var out runResponse
	url := fmt.Sprintf("%s/v1/agents/%s/runs/%s", c.cfg.CursorAPIBase, agentID, runID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return out, err
	}
	c.auth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return out, fmt.Errorf("cursor get run %d: %s", resp.StatusCode, string(body))
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return out, err
	}
	return out, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func normalizeRepoURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", fmt.Errorf("repoUrl 为空")
	}
	if strings.HasPrefix(u, "git@") {
		at := strings.Index(u, "@")
		colon := strings.Index(u, ":")
		if at < 0 || colon < 0 || colon <= at {
			return "", fmt.Errorf("无法解析 SSH 地址：%s", raw)
		}
		host := u[at+1 : colon]
		path := strings.TrimSuffix(u[colon+1:], ".git")
		path = strings.TrimPrefix(path, "/")
		return "https://" + host + "/" + path, nil
	}
	if strings.HasPrefix(u, "ssh://") {
		u = strings.TrimPrefix(u, "ssh://")
		u = strings.TrimPrefix(u, "git@")
		u = strings.TrimSuffix(u, ".git")
		return "https://" + u, nil
	}
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		return strings.TrimSuffix(u, ".git"), nil
	}
	if strings.Count(u, "/") == 1 && !strings.Contains(u, "://") {
		return "https://github.com/" + u, nil
	}
	return "", fmt.Errorf("不支持的仓库地址：%s", raw)
}
