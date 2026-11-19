import React from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import { PageBoundary } from "./components/ErrorPage";
import "./styles.css";
import "./studio.css";
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <PageBoundary><App /></PageBoundary>
  </React.StrictMode>,
);
