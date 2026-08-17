import { Link, Route, Routes } from "react-router-dom";
import { HomePage } from "./pages/HomePage";
import { ProjectPage } from "./pages/ProjectPage";

export function App() {
  return (
    <div className="app-shell board-wide">
      <header className="topbar">
        <Link to="/" className="brand">
          <strong>Dev Line</strong>
          <span>本地研发看板 · 需求 → 上线</span>
        </Link>
      </header>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/projects/:id" element={<ProjectPage />} />
      </Routes>
    </div>
  );
}
