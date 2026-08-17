import type { EventLog, Project, StageMeta } from "./types";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
    ...init,
  });
  if (res.status === 204) {
    return undefined as T;
  }
  const data = await res.json();
  if (!res.ok) {
    const err = new Error(data.error || data.message || `请求失败 ${res.status}`) as Error & {
      project?: Project;
    };
    if (data.project) err.project = data.project;
    throw err;
  }
  return data as T;
}

export const api = {
  meta: () => request<{ stages: StageMeta[]; mockAI: boolean }>("/api/meta"),
  listProjects: () => request<Project[]>("/api/projects"),
  getProject: (id: string) => request<Project>(`/api/projects/${id}`),
  createProject: (body: {
    title: string;
    requirement: string;
    repoPath: string;
    repoUrl: string;
    startingRef: string;
    deployScript: string;
    prodDeployScript: string;
  }) =>
    request<Project>("/api/projects", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  deleteProject: (id: string) =>
    request<void>(`/api/projects/${id}`, { method: "DELETE" }),
  listEvents: (id: string) => request<EventLog[]>(`/api/projects/${id}/events`),
  run: (id: string, notes = "") =>
    request<Project>(`/api/projects/${id}/run`, {
      method: "POST",
      body: JSON.stringify({ notes }),
    }),
  rerunCode: (id: string, notes = "") =>
    request<Project>(`/api/projects/${id}/rerun-code`, {
      method: "POST",
      body: JSON.stringify({ notes }),
    }),
  sync: (id: string) =>
    request<Project>(`/api/projects/${id}/sync`, { method: "POST", body: "{}" }),
  review: (id: string, decision: "approve" | "reject", comment = "") =>
    request<Project>(`/api/projects/${id}/review`, {
      method: "POST",
      body: JSON.stringify({ decision, comment }),
    }),
  verify: (id: string, body: { passed: boolean; notes: string; bugDesc: string }) =>
    request<Project>(`/api/projects/${id}/verify`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
};
