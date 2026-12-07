import { Brand } from "./Shell";
import { Component, useEffect } from "react";
import type { ReactNode } from "react";
import { APIError } from "../api/client";

const errors = {
  403: ["Access denied", "You don’t have permission to open this page."],
  404: ["Page not found", "This page may have moved or the address may be incorrect."],
  405: ["Method not allowed", "foss.fm can’t open this page with that request."],
  500: ["Something went wrong", "foss.fm couldn’t load this page. Please try again."],
  503: ["foss.fm is unavailable", "The server couldn’t load this page. Try again in a moment."],
} as const;

export type PageErrorStatus = keyof typeof errors;

export function isPageError(status: number): status is PageErrorStatus {
  return Object.hasOwn(errors, status);
}

export function ErrorPage({ status, message, onRetry, embedded = false }: {
  status: PageErrorStatus;
  message?: string;
  onRetry?: () => void;
  embedded?: boolean;
}) {
  const [heading, description] = errors[status];
  useEffect(() => {
    const previous = document.title;
    document.title = `${heading} · foss.fm`;
    return () => { document.title = previous; };
  }, [heading]);

  const Container = embedded ? "div" : "main";
  return (
    <Container className={embedded ? "auth-page embedded-error" : "auth-page"}>
      <section className="auth-card error-card" aria-labelledby="error-title">
        {!embedded && <Brand href="/" />}
        <span className="error-code">{status}</span>
        <h1 id="error-title">{heading}</h1>
        <p role={status >= 500 ? "alert" : undefined}>{message || description}</p>
        <div className="settings-actions error-actions">
          {onRetry && <button className="settings-button primary" onClick={onRetry}>Try again</button>}
          <a className={`settings-button${onRetry ? "" : " primary"}`} href={embedded ? "#overview" : "/"}>{embedded ? "Back to overview" : "Back to foss.fm"}</a>
        </div>
      </section>
    </Container>
  );
}

export function LoadFailure({ error, onRetry }: { error: Error; onRetry: () => void }) {
  const code = error instanceof APIError ? error.status : 503;
  const status = isPageError(code) ? code : 503;
  return <ErrorPage status={status} message={error instanceof APIError ? error.message : undefined}
    onRetry={status >= 500 ? onRetry : undefined} />;
}

export class PageBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  render() {
    if (this.state.failed) return <ErrorPage status={500} onRetry={() => location.reload()} />;
    return this.props.children;
  }
}
