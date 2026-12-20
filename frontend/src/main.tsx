import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/app.css";
import "./styles/board.css";
import "./styles/steps.css";
import "./styles/tasks.css";
import "./styles/projects.css";
import "./styles/plans.css";
import "./styles/sessions.css";
import "./styles/recipes.css";
import "./styles/quality.css";
import "./styles/pullrequests.css";
import "./styles/markdown.css";

import { App } from "./App";
import { core } from "./core";
import { CoreProvider } from "./CoreContext";
import { keepTheWindowInTheApp, reportViolations } from "./security";

reportViolations(core);
keepTheWindowInTheApp(core);

const root = document.getElementById("root");
if (root === null) {
  throw new Error("index.html has no #root element");
}

createRoot(root).render(
  <StrictMode>
    <CoreProvider core={core}>
      <App />
    </CoreProvider>
  </StrictMode>,
);
