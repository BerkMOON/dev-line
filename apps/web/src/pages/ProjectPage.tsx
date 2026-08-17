import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import Markdown from "react-markdown";
import { api } from "../api";
import {
  AI_STAGES,
  REVIEW_STAGES,
  isBusyAI,
  type EventLog,
  type Project,
  type Stage,
  type StageMeta,
} from "../types";

const RUN_LABEL: Partial<Record<Stage, string>> = {
  draft: "生成 PRD",
  prd_generating: "继续生成 PRD",
  tech_generating: "生成技术方案",
  coding: "开始写代码",
  deploying_test: "部署测试环境",
  bugfixing: "修复 Bug",
  deploying_prod: "上线生产",
};

export function ProjectPage() {
  const { id = "" } = useParams();
  const [project, setProject] = useState<Project | null>(null);
  const [stages, setStages] = useState<StageMeta[]>([]);
  const [events, setEvents] = useState<EventLog[]>([]);
  const [tab, setTab] = useState<"prd" | "tech" | "code" | "deploy">("prd");
  const [comment, setComment] = useState("");
  const [verifyNotes, setVerifyNotes] = useState("");
  const [bugDesc, setBugDesc] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function refresh() {
    const [p, meta, ev] = await Promise.all([
      api.getProject(id),
      api.meta(),
      api.listEvents(id),
    ]);
    setProject(p);
    setStages(meta.stages);
    setEvents(ev);
    if (p.prdMarkdown) setTab("prd");
    if (p.techMarkdown) setTab("tech");
    if (p.codeSummary) setTab("code");
    if (p.deployLog) setTab("deploy");
  }

  useEffect(() => {
    refresh().catch((e) => setError(String(e.message || e)));
  }, [id]);

  // 后台任务运行中：轮询，刷新页面也不影响后端
  useEffect(() => {
    if (!project || !isBusyAI(project)) return;
    const t = setInterval(() => {
      api
        .getProject(id)
        .then((p) => {
          setProject(p);
          if (!isBusyAI(p)) {
            api.listEvents(id).then(setEvents).catch(() => undefined);
          }
        })
        .catch(() => undefined);
    }, 3000);
    return () => clearInterval(t);
  }, [id, project?.jobRunning, project?.runStatus, project?.stage]);

  const activeIndex = useMemo(() => {
    if (!project) return -1;
    return stages.findIndex((s) => s.id === project.stage);
  }, [project, stages]);

  async function wrap(fn: () => Promise<Project>) {
    setBusy(true);
    setError("");
    try {
      const p = await fn();
      setProject(p);
      setEvents(await api.listEvents(id));
      setComment("");
    } catch (err) {
      const e = err as Error & { project?: Project };
      setError(e.message || String(err));
      if (e.project) setProject(e.project);
      else {
        try {
          await refresh();
        } catch {
          /* ignore */
        }
      }
    } finally {
      setBusy(false);
    }
  }

  if (!project) {
    return (
      <div className="panel">
        <p className="muted">{error || "加载中…"}</p>
        <Link className="btn ghost" to="/">
          返回
        </Link>
      </div>
    );
  }

  const running = isBusyAI(project);
  const canRun = AI_STAGES.includes(project.stage) && !running;
  const canReview = REVIEW_STAGES.includes(project.stage) && !running;
  const canVerify = project.stage === "verifying" && !running;
  const canRerunCode =
    ["tech_review", "code_review", "coding"].includes(project.stage) && !running;
  const gitReviewUrl = project.prUrl || project.branchUrl;

  return (
    <div className="stack detail-shell">
      <div className="row" style={{ justifyContent: "space-between" }}>
        <div>
          <Link className="muted" to="/">
            ← 全部项目
          </Link>
          <h1 style={{ marginTop: 8 }}>{project.title}</h1>
          <p className="muted">{project.requirement}</p>
        </div>
        <button
          className="btn danger"
          disabled={busy || running}
          onClick={() =>
            wrap(async () => {
              await api.deleteProject(id);
              window.location.href = "/";
              return project;
            })
          }
        >
          删除
        </button>
      </div>

      <section className="panel stack">
        <h2>流水线</h2>
        <div className="pipeline">
          {stages.map((s, idx) => {
            const active = s.id === project.stage;
            const done = activeIndex >= 0 && idx < activeIndex;
            return (
              <div
                key={s.id}
                className={`step ${active ? "active" : ""} ${done ? "done" : ""}`}
              >
                <div className="idx">{String(idx + 1).padStart(2, "0")}</div>
                <div className="label">{s.label}</div>
                <span className={`kind ${s.kind}`}>{s.kind}</span>
              </div>
            );
          })}
        </div>
      </section>

      {(project.agentId || project.runStatus || running) && (
        <section className="panel stack status-panel">
          <div className="row" style={{ justifyContent: "space-between" }}>
            <h2 style={{ margin: 0 }}>Cursor 状态</h2>
            <div className="row">
              {running ? <span className="badge ok">后台运行中</span> : null}
              <span className="badge">{project.runStatus || "—"}</span>
            </div>
          </div>
          <p className="muted" style={{ margin: 0, fontSize: "0.9rem" }}>
            刷新页面不会中断云端任务。可点「同步进度」拉取最新结果；超时后也可在此恢复。
          </p>
          <div className="status-grid">
            <div>
              <div className="muted">Agent</div>
              {project.agentUrl ? (
                <a className="ext-link" href={project.agentUrl} target="_blank" rel="noreferrer">
                  打开 Cursor Agents
                </a>
              ) : (
                <span>{project.agentId || "—"}</span>
              )}
            </div>
            <div>
              <div className="muted">Run</div>
              <code>{project.runId || "—"}</code>
            </div>
            <div>
              <div className="muted">分支</div>
              <span>{project.gitBranch || "尚未推送"}</span>
            </div>
            <div>
              <div className="muted">Git 审核</div>
              {gitReviewUrl ? (
                <a className="ext-link" href={gitReviewUrl} target="_blank" rel="noreferrer">
                  {project.prUrl ? "打开 Pull Request" : "打开分支"}
                </a>
              ) : (
                <span>—</span>
              )}
            </div>
          </div>
          <div className="row">
            <button
              className="btn"
              disabled={busy}
              onClick={() => wrap(() => api.sync(id))}
            >
              同步 Cursor 进度
            </button>
            {canRerunCode ? (
              <button
                className="btn"
                disabled={busy}
                onClick={() => wrap(() => api.rerunCode(id, comment))}
              >
                重新生成代码
              </button>
            ) : null}
          </div>
        </section>
      )}

      <div className="grid-2">
        <section className="panel stack">
          <h2>当前操作</h2>
          {project.lastError ? <div className="error">{project.lastError}</div> : null}
          {error ? <div className="error">{error}</div> : null}

          {running ? (
            <p className="muted">
              AI 正在后台执行（{project.runStatus || "RUNNING"}）。可离开页面，稍后回来或点同步。
            </p>
          ) : null}

          {canRun ? (
            <div className="stack">
              <p className="muted">
                点击后会立刻启动 Cursor Agent（写代码会开新分支并尽量建 PR），然后后台等待；刷新不影响。
              </p>
              <label>
                补充说明（可选）
                <textarea
                  value={comment}
                  onChange={(e) => setComment(e.target.value)}
                  placeholder="给 Agent 的额外约束"
                />
              </label>
              <button
                className="btn primary"
                disabled={busy}
                onClick={() => wrap(() => api.run(id, comment))}
              >
                {busy ? "启动中…" : RUN_LABEL[project.stage] ?? "执行"}
              </button>
            </div>
          ) : null}

          {canReview ? (
            <div className="stack">
              {project.stage === "code_review" ? (
                <>
                  <p className="muted">
                    代码审核请直接在 Git 上查看分支 / PR。确认没问题后再点通过。
                  </p>
                  {gitReviewUrl ? (
                    <a
                      className="btn primary"
                      href={gitReviewUrl}
                      target="_blank"
                      rel="noreferrer"
                      style={{ display: "inline-flex", textAlign: "center" }}
                    >
                      {project.prUrl ? "在 GitHub 打开 PR 审核" : "在 GitHub 打开分支审核"}
                    </a>
                  ) : (
                    <p className="muted">
                      还没有分支/PR 链接。可先「同步 Cursor 进度」，或「重新生成代码」。
                    </p>
                  )}
                </>
              ) : (
                <p className="muted">人工审核：通过进入下一阶段，驳回回退。</p>
              )}
              <label>
                审核意见
                <textarea
                  value={comment}
                  onChange={(e) => setComment(e.target.value)}
                />
              </label>
              <div className="row">
                <button
                  className="btn primary"
                  disabled={busy}
                  onClick={() => wrap(() => api.review(id, "approve", comment))}
                >
                  通过
                </button>
                <button
                  className="btn"
                  disabled={busy}
                  onClick={() => wrap(() => api.review(id, "reject", comment))}
                >
                  驳回
                </button>
                {project.stage === "code_review" || project.stage === "tech_review" ? (
                  <button
                    className="btn"
                    disabled={busy}
                    onClick={() => wrap(() => api.rerunCode(id, comment))}
                  >
                    重新生成代码
                  </button>
                ) : null}
              </div>
            </div>
          ) : null}

          {canVerify ? (
            <div className="stack">
              <p className="muted">测试环境验证结果。</p>
              <label>
                验证备注
                <textarea
                  value={verifyNotes}
                  onChange={(e) => setVerifyNotes(e.target.value)}
                />
              </label>
              <label>
                Bug 描述（不通过时填写）
                <textarea
                  value={bugDesc}
                  onChange={(e) => setBugDesc(e.target.value)}
                />
              </label>
              <div className="row">
                <button
                  className="btn primary"
                  disabled={busy}
                  onClick={() =>
                    wrap(() =>
                      api.verify(id, {
                        passed: true,
                        notes: verifyNotes,
                        bugDesc: "",
                      }),
                    )
                  }
                >
                  验证通过，准备上线
                </button>
                <button
                  className="btn"
                  disabled={busy}
                  onClick={() =>
                    wrap(() =>
                      api.verify(id, {
                        passed: false,
                        notes: verifyNotes,
                        bugDesc,
                      }),
                    )
                  }
                >
                  不通过，修 Bug
                </button>
              </div>
            </div>
          ) : null}

          {project.stage === "done" ? (
            <p className="muted">已完成。可在右侧查看产物与事件流。</p>
          ) : null}

          <div className="muted" style={{ fontSize: "0.85rem" }}>
            repoUrl: {project.repoUrl || "-"}
          </div>
        </section>

        <section className="panel stack">
          <h2>产物</h2>
          <div className="tabs">
            {(
              [
                ["prd", "PRD"],
                ["tech", "技术方案"],
                ["code", "代码摘要"],
                ["deploy", "部署日志"],
              ] as const
            ).map(([key, label]) => (
              <button
                key={key}
                className={`tab ${tab === key ? "active" : ""}`}
                onClick={() => setTab(key)}
              >
                {label}
              </button>
            ))}
          </div>
          {tab === "prd" ? (
            project.prdMarkdown ? (
              <div className="markdown">
                <Markdown>{project.prdMarkdown}</Markdown>
              </div>
            ) : (
              <p className="muted">尚未生成</p>
            )
          ) : null}
          {tab === "tech" ? (
            project.techMarkdown ? (
              <div className="markdown">
                <Markdown>{project.techMarkdown}</Markdown>
              </div>
            ) : (
              <p className="muted">尚未生成</p>
            )
          ) : null}
          {tab === "code" ? (
            project.codeSummary ? (
              <pre className="pre">{project.codeSummary}</pre>
            ) : (
              <p className="muted">尚未生成</p>
            )
          ) : null}
          {tab === "deploy" ? (
            project.deployLog ? (
              <pre className="pre">{project.deployLog}</pre>
            ) : (
              <p className="muted">尚未部署</p>
            )
          ) : null}
        </section>
      </div>

      <section className="panel stack">
        <h2>事件</h2>
        <ul className="events">
          {events.map((e) => (
            <li key={e.id}>
              <time>{new Date(e.createdAt).toLocaleString()}</time>
              <strong>{e.type}</strong> — {e.message}
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
