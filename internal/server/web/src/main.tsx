import React from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import ReactDOM from "react-dom/client";
import App from "./App";
import "./index.css";
import "@fontsource-variable/merriweather";
import { queryClient } from "./lib/query";
import { prefetchSettings } from "./lib/settings-data";
import { appPath, startRouting } from "./lib/location";
import { githubRoute } from "./lib/github-route";
import { listenForOpenSettings } from "./lib/settings-route";

const github = githubRoute(location.pathname, location.search);
if (github && !location.hash.startsWith("#/")) {
  history.replaceState(null, "", appPath(github));
}
startRouting();

prefetchSettings();
listenForOpenSettings();

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <App />
    </QueryClientProvider>
  </React.StrictMode>,
);
