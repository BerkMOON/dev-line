package models

import "time"

type Stage string

const (
	StageDraft           Stage = "draft"
	StagePRDGenerating   Stage = "prd_generating"
	StagePRDReview       Stage = "prd_review"
	StageTechGenerating  Stage = "tech_generating"
	StageTechReview      Stage = "tech_review"
	StageCoding          Stage = "coding"
	StageCodeReview      Stage = "code_review"
	StageDeployingTest   Stage = "deploying_test"
	StageVerifying       Stage = "verifying"
	StageBugFixing       Stage = "bugfixing"
	StageDeployingProd   Stage = "deploying_prod"
	StageDone            Stage = "done"
)

var PipelineOrder = []Stage{
	StageDraft,
	StagePRDGenerating,
	StagePRDReview,
	StageTechGenerating,
	StageTechReview,
	StageCoding,
	StageCodeReview,
	StageDeployingTest,
	StageVerifying,
	StageBugFixing,
	StageDeployingProd,
	StageDone,
}

type StageMeta struct {
	Label string `json:"label"`
	Kind  string `json:"kind"` // human | ai | done
}

var StageMetaMap = map[Stage]StageMeta{
	StageDraft:          {Label: "新建需求", Kind: "human"},
	StagePRDGenerating:  {Label: "生成 PRD", Kind: "ai"},
	StagePRDReview:      {Label: "审核 PRD", Kind: "human"},
	StageTechGenerating: {Label: "生成技术方案", Kind: "ai"},
	StageTechReview:     {Label: "审核技术方案", Kind: "human"},
	StageCoding:         {Label: "写代码", Kind: "ai"},
	StageCodeReview:     {Label: "审核代码", Kind: "human"},
	StageDeployingTest:  {Label: "部署测试环境", Kind: "ai"},
	StageVerifying:      {Label: "验证", Kind: "human"},
	StageBugFixing:      {Label: "Bug 修复", Kind: "ai"},
	StageDeployingProd:  {Label: "上线", Kind: "ai"},
	StageDone:           {Label: "已完成", Kind: "done"},
}

// IsAIStage 表示后台可能正在跑 Agent
func IsAIStage(s Stage) bool {
	switch s {
	case StagePRDGenerating, StageTechGenerating, StageCoding,
		StageDeployingTest, StageBugFixing, StageDeployingProd:
		return true
	default:
		return false
	}
}

type Project struct {
	ID               string    `json:"id"`
	Title            string    `json:"title"`
	Requirement      string    `json:"requirement"`
	RepoPath         string    `json:"repoPath"`
	RepoURL          string    `json:"repoUrl"`
	StartingRef      string    `json:"startingRef"`
	DeployScript     string    `json:"deployScript"`
	ProdDeployScript string    `json:"prodDeployScript"`
	Stage            Stage     `json:"stage"`
	PRDMarkdown      string    `json:"prdMarkdown"`
	TechMarkdown     string    `json:"techMarkdown"`
	CodeSummary      string    `json:"codeSummary"`
	DeployLog        string    `json:"deployLog"`
	VerifyNotes      string    `json:"verifyNotes"`
	AgentID          string    `json:"agentId"`
	AgentURL         string    `json:"agentUrl"`
	RunID            string    `json:"runId"`
	RunStatus        string    `json:"runStatus"`
	GitBranch        string    `json:"gitBranch"`
	PrURL            string    `json:"prUrl"`
	BranchURL        string    `json:"branchUrl"`
	JobRunning       bool      `json:"jobRunning"`
	LastError        string    `json:"lastError"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type Event struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Type      string    `json:"type"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

type CreateProjectRequest struct {
	Title            string `json:"title"`
	Requirement      string `json:"requirement"`
	RepoPath         string `json:"repoPath"`
	RepoURL          string `json:"repoUrl"`
	StartingRef      string `json:"startingRef"`
	DeployScript     string `json:"deployScript"`
	ProdDeployScript string `json:"prodDeployScript"`
}

type ReviewRequest struct {
	Decision string `json:"decision"`
	Comment  string `json:"comment"`
}

type VerifyRequest struct {
	Passed  bool   `json:"passed"`
	Notes   string `json:"notes"`
	BugDesc string `json:"bugDesc"`
}

type RunRequest struct {
	Notes string `json:"notes"`
}

type RerunRequest struct {
	Notes string `json:"notes"`
	// code | prd | tech — 默认 code
	Target string `json:"target"`
}
