import { useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { navigate, useRoute } from "./router";
import { projectsHash } from "./types";
import { setUi } from "./store";
import "./shell.css";
import { bus } from "./lib/bus";
import Header from "./components/Header";
import Sidebar, { SettingsRail } from "./components/Sidebar";
import PhoneShare from "./components/PhoneShare";
import SearchModal from "./components/SearchModal";
import KeyboardHint from "./components/KeyboardHint";
import ShortcutSheet from "./components/ShortcutSheet";
import { installModifierHold } from "./lib/modifier-hold";
import OverviewPage from "./pages/OverviewPage";
import PipelinePage from "./pages/PipelinePage";
import LayerPage from "./pages/LayerPage";
import { BlastRadiusPage } from "./pages/BlastRadiusPage";
import FilesPage from "./pages/FilesPage";
import CommentsPage from "./pages/CommentsPage";
import HistoryPage from "./pages/HistoryPage";
import ProjectsPage from "./pages/ProjectsPage";
import SettingsModal from "./components/settings/SettingsModal";

export default function App() {
  const route = useRoute();
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  useMemo(
    () => bus.on("open-search", () => setUi({ searchOpen: true })),
    [],
  );
  // Global ⌘K / Ctrl+K opens search from anywhere. SearchModal handles its
  // own Escape close locally, so this listener only carries the shortcut.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        bus.emit("open-search");
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  // Holding Cmd/Ctrl alone for a second opens the searchable shortcut sheet.
  useEffect(
    () =>
      installModifierHold(window, () => {
        // The settings dialog sits above the sheet and lists shortcuts itself.
        if (!document.querySelector("dialog[open]")) setUi({ shortcutsOpen: true });
      }),
    [],
  );

  // There is no default project: every project-less URL lands on the list.
  useEffect(() => {
    if (route.name !== "projects" && !route.projectID) navigate(projectsHash());
  }, [route.projectID, route.name]);

  let content: ReactNode;
  switch (route.name) {
    case "projects":
      content = <ProjectsPage />;
      break;
    case "overview":
      content = <OverviewPage />;
      break;
    case "blast":
      content = <BlastRadiusPage />;
      break;
    case "pipeline":
      content = <PipelinePage projectID={route.projectID} pass={route.pass} />;
      break;
    case "layer":
      content = <LayerPage layerId={route.layerId} />;
      break;
    case "files":
      content = <FilesPage file={route.file} />;
      break;
    case "comments":
      content = <CommentsPage />;
      break;
    case "history":
      content = <HistoryPage />;
      break;
  }

  const standalone = route.name === "projects";
  return (
    <div className="lr-shell flex h-full flex-col bg-ink-950">
      {!standalone ? (
        <div className="shrink-0 lg:hidden">
          <Header onOpenSidebar={() => setMobileNavOpen(true)} />
        </div>
      ) : null}
      {!standalone ? (
        <div className="flex min-h-0 min-w-0 flex-1">
          <Sidebar
            mobileOpen={mobileNavOpen}
            onMobileOpenChange={setMobileNavOpen}
          />
          <main className="relative min-h-0 min-w-0 flex-1">{content}</main>
        </div>
      ) : (
        <div className="flex min-h-0 flex-1">
          <SettingsRail />
          <main className="min-h-0 min-w-0 flex-1 overflow-y-auto">{content}</main>
        </div>
      )}
      <SearchModal />
      <ShortcutSheet />
      <PhoneShare />
      <SettingsModal />
      <KeyboardHint />
    </div>
  );
}
