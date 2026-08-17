import { FormEvent, useEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api } from "../api";
import type { Project, Stage, StageMeta } from "../types";

const emptyForm = {
  title: "",
  requirement: "",
  repoPath: "",
  repoUrl: "",
  startingRef: "",
  deployScript: "",
  prodDeployScript: "",
};

function hasDeploy(p: Project) {
  return Boolean(p.deployScript?.trim() || p.prodDeployScript?.trim());
}

export function HomePage() {
  const navigate = useNavigate();
  const [projects, setProjects] = useState<Project[]>([]);
  const [stages, setStages] = useState<StageMeta[]>([]);
  const [mockAI, setMockAI] = useState(true);
  const [form, setForm] = useState(emptyForm);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [doneCollapsed, setDoneCollapsed] = useState(false);

  async function refresh() {
    const [list, meta] = await Promise.all([api.listProjects(), api.meta()]);
    setProjects(list);
    setStages(meta.stages);
    setMockAI(meta.mockAI);
  }

  useEffect(() => {
    refresh().catch((e) => setError(String(e.message || e)));
  }, []);

  const byStage = useMemo(() => {
    const map = new Map<Stage, Project[]>();
    for (const s of stages) {
      map.set(s.id, []);
    }
    for (const p of projects) {
      const list = map.get(p.stage) ?? [];
      list.push(p);
      map.set(p.stage, list);
    }
    return map;
  }, [projects, stages]);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const created = await api.createProject(form);
      setForm(emptyForm);
      setCreateOpen(false);
      await refresh();
      navigate(`/projects/${created.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="board-page stack">
      <div className="board-toolbar">
        <div>
          <h1>研发看板</h1>
          <p className="muted">
            按流水线阶段查看所有需求。点击卡片进入详情；阶段只能通过审核/执行推进。
          </p>
        </div>
        <div className="row">
          {mockAI ? (
            <span className="badge">Mock 模式</span>
          ) : (
            <span className="badge ok">Cursor 已连接</span>
          )}
          <button
            type="button"
            className="btn primary"
            onClick={() => {
              setError("");
              setCreateOpen(true);
            }}
          >
            新建需求
          </button>
        </div>
      </div>

      {error && !createOpen ? <div className="error">{error}</div> : null}

      <div className="board-scroll">
        <div className="board">
          {stages.map((stage) => {
            const cards = byStage.get(stage.id) ?? [];
            const isDone = stage.id === "done";
            const collapsed = isDone && doneCollapsed;

            return (
              <section key={stage.id} className={`board-column kind-${stage.kind}`}>
                <header className="board-column-header">
                  <div>
                    <div className="board-column-title">{stage.label}</div>
                    <div className={`kind ${stage.kind}`}>{stage.kind}</div>
                  </div>
                  <div className="row">
                    <span className="board-count">{cards.length}</span>
                    {isDone ? (
                      <button
                        type="button"
                        className="btn ghost board-collapse"
                        onClick={() => setDoneCollapsed((v) => !v)}
                      >
                        {collapsed ? "展开" : "折叠"}
                      </button>
                    ) : null}
                  </div>
                </header>

                {!collapsed ? (
                  <div className="board-cards">
                    {cards.length === 0 ? (
                      <div className="board-empty muted">暂无</div>
                    ) : (
                      cards.map((p) => (
                        <Link
                          key={p.id}
                          to={`/projects/${p.id}`}
                          className="board-card"
                        >
                          <strong className="board-card-title">{p.title}</strong>
                          <p className="board-card-req muted">
                            {p.requirement.slice(0, 80)}
                            {p.requirement.length > 80 ? "…" : ""}
                          </p>
                          <div className="board-card-meta">
                            <span>
                              {new Date(p.updatedAt).toLocaleString()}
                            </span>
                            {hasDeploy(p) ? (
                              <span className="chip">有部署</span>
                            ) : (
                              <span className="chip muted-chip">无部署</span>
                            )}
                          </div>
                        </Link>
                      ))
                    )}
                  </div>
                ) : (
                  <div className="board-empty muted">已折叠 {cards.length} 项</div>
                )}
              </section>
            );
          })}
        </div>
      </div>

      {createOpen ? (
        <div
          className="modal-backdrop"
          onClick={() => !busy && setCreateOpen(false)}
          role="presentation"
        >
          <div
            className="modal panel stack"
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            aria-modal="true"
            aria-labelledby="create-title"
          >
            <div className="row" style={{ justifyContent: "space-between" }}>
              <h2 id="create-title">新建需求</h2>
              <button
                type="button"
                className="btn ghost"
                disabled={busy}
                onClick={() => setCreateOpen(false)}
              >
                关闭
              </button>
            </div>
            <p className="muted" style={{ fontSize: "0.85rem" }}>
              写代码需填远程仓库（HTTPS 或 SSH）。部署脚本选填，App 可留空。
            </p>
            <form className="stack" onSubmit={onSubmit}>
              <label>
                标题
                <input
                  required
                  autoFocus
                  value={form.title}
                  onChange={(e) => setForm({ ...form, title: e.target.value })}
                  placeholder="例如：用户积分兑换"
                />
              </label>
              <label>
                需求描述
                <textarea
                  required
                  value={form.requirement}
                  onChange={(e) =>
                    setForm({ ...form, requirement: e.target.value })
                  }
                  placeholder="用自然语言描述背景、目标和约束"
                />
              </label>
              <label>
                本地仓库路径（可选）
                <input
                  value={form.repoPath}
                  onChange={(e) =>
                    setForm({ ...form, repoPath: e.target.value })
                  }
                  placeholder="/Users/you/project/foo"
                />
              </label>
              <label>
                远程仓库 URL（写代码阶段需要）
                <input
                  value={form.repoUrl}
                  onChange={(e) => setForm({ ...form, repoUrl: e.target.value })}
                  placeholder="https://github.com/org/repo 或 git@github.com:org/repo.git"
                />
              </label>
              <label>
                默认分支（可选，留空=仓库默认分支）
                <input
                  value={form.startingRef}
                  onChange={(e) =>
                    setForm({ ...form, startingRef: e.target.value })
                  }
                  placeholder="例如 master / develop，不要填不存在的 main"
                />
              </label>
              <label>
                测试部署脚本（可选）
                <input
                  value={form.deployScript}
                  onChange={(e) =>
                    setForm({ ...form, deployScript: e.target.value })
                  }
                  placeholder="留空 = 跳过"
                />
              </label>
              <label>
                生产部署脚本（可选）
                <input
                  value={form.prodDeployScript}
                  onChange={(e) =>
                    setForm({ ...form, prodDeployScript: e.target.value })
                  }
                  placeholder="留空 = 跳过"
                />
              </label>
              {error ? <div className="error">{error}</div> : null}
              <div className="row">
                <button className="btn primary" disabled={busy} type="submit">
                  {busy ? "创建中…" : "创建并打开"}
                </button>
                <button
                  type="button"
                  className="btn"
                  disabled={busy}
                  onClick={() => setCreateOpen(false)}
                >
                  取消
                </button>
              </div>
            </form>
          </div>
        </div>
      ) : null}
    </div>
  );
}
