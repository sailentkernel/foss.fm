import { Component, useEffect } from "react";
import type { ReactNode } from "react";
import { APIError } from "../api/client";

const errors = {
  403: ["Access denied", "You don’t have permission to open this page."],
  404: ["Page not found", "This page may have moved or the address may be incorrect."],
  405: ["Method not allowed", "Viewer can’t open this page with that request."],
  500: ["Something went wrong", "Viewer couldn’t load this page. Please try again."],
  503: ["Viewer is unavailable", "The server couldn’t load this page. Try again in a moment."],
} as const;

export type PageErrorStatus = keyof typeof errors;

export function isPageError(status: number): status is PageErrorStatus {
  return Object.hasOwn(errors, status);
}

export function ErrorPage({ status, message, onRetry }: {
  status: PageErrorStatus;
  message?: string;
  onRetry?: () => void;
}) {
  const [heading, description] = errors[status];
  useEffect(() => {
    const previous = document.title;
    document.title = `${heading} · Maloja Viewer`;
    return () => { document.title = previous; };
  }, [heading]);

  return (
    <main className="auth-page">
      <section className="auth-card error-card" aria-labelledby="error-title">
        <a className="brand" href="/" aria-label="Maloja Viewer home"><span>maloja<b>.</b></span></a>
        <span className="error-code">{status}</span>
        <h1 id="error-title">{heading}</h1>
        <p role={status >= 500 ? "alert" : undefined}>{message || description}</p>
        <div className="settings-actions error-actions">
          {onRetry && <button className="settings-button primary" onClick={onRetry}>Try again</button>}
          <a className={`settings-button${onRetry ? "" : " primary"}`} href="/">Back to Viewer</a>
        </div>
      </section>
    </main>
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
