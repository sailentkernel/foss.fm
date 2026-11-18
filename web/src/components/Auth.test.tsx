// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { SignIn } from "./Auth";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
});

function registration() {
  history.replaceState(null, "", "/#register");
  const signedIn = vi.fn();
  render(<SignIn onSignedIn={signedIn} />);
  return signedIn;
}

function enterPassword(password: string) {
  fireEvent.change(screen.getByLabelText("Password", { exact: true }), { target: { value: password } });
}

it("shows remaining password characters and changes the meter as requirements are met", () => {
  registration();
  expect(document.title).toBe("Create account — Maloja Viewer");
  const meter = screen.getByRole("meter", { name: "Password requirements" });
  expect(meter).toHaveAttribute("aria-valuenow", "0");
  expect(meter).toHaveAttribute("aria-valuetext", "Use at least 15 characters");
  enterPassword("a few");
  expect(meter).toHaveAttribute("aria-valuetext", "10 more characters needed");
  expect(meter.closest(".auth-password-meter")).toHaveAttribute("data-state", "short");
  enterPassword("a few more");
  expect(meter.closest(".auth-password-meter")).toHaveAttribute("data-state", "almost");
  enterPassword("a few more words");
  expect(meter).toHaveAttribute("aria-valuenow", "15");
  expect(meter).toHaveAttribute("aria-valuetext", "Length requirement met");
  expect(meter.closest(".auth-password-meter")).toHaveAttribute("data-state", "ready");
  enterPassword("short");
  expect(meter).toHaveAttribute("aria-valuenow", "5");
  expect(meter.closest(".auth-password-meter")).toHaveAttribute("data-state", "short");
});

it("matches the server's Unicode character count and UTF-8 byte boundary", async () => {
  const fetcher = vi.fn();
  vi.stubGlobal("fetch", fetcher);
  registration();
  const meter = screen.getByRole("meter");
  enterPassword("🎵".repeat(14));
  expect(meter).toHaveAttribute("aria-valuetext", "1 more character needed");
  enterPassword("🎵".repeat(15));
  expect(meter).toHaveAttribute("aria-valuetext", "Length requirement met");
  enterPassword("🎵".repeat(128));
  expect(meter).toHaveAttribute("aria-valuetext", "Length requirement met");
  enterPassword("🎵".repeat(129));
  expect(meter).toHaveAttribute("aria-valuetext", "Password is too long");
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: "fixture-listener" } });
  fireEvent.click(screen.getByRole("button", { name: "Create account" }));
  expect(screen.getByLabelText("Password", { exact: true })).toHaveFocus();
  expect(fetcher).not.toHaveBeenCalled();
});

it("keeps invalid registration local and focuses the field that needs fixing", () => {
  const fetcher = vi.fn();
  vi.stubGlobal("fetch", fetcher);
  registration();
  fireEvent.click(screen.getByRole("button", { name: "Create account" }));
  expect(screen.getByLabelText("Username")).toHaveFocus();
  expect(screen.getByText("Enter a username.")).toBeVisible();
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: ".listener" } });
  expect(screen.getByText("Start with a letter or number.")).toBeVisible();
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: "fixture-listener" } });
  enterPassword("short");
  fireEvent.click(screen.getByRole("button", { name: "Create account" }));
  expect(screen.getByLabelText("Password", { exact: true })).toHaveFocus();
  expect(screen.getByText("10 more characters needed")).toBeVisible();
  expect(fetcher).not.toHaveBeenCalled();
});

it("submits a valid passphrase and attaches a taken-username response to the username", async () => {
  const fetcher = vi.fn(async () => new Response(JSON.stringify({ error: { message: "Choose a different username." } }), {
    status: 409, headers: { "content-type": "application/json" },
  }));
  vi.stubGlobal("fetch", fetcher);
  registration();
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: "fixture-listener" } });
  enterPassword("a few unrelated words");
  fireEvent.click(screen.getByRole("button", { name: "Create account" }));
  await screen.findByText("That username is taken. Try another.");
  expect(fetcher).toHaveBeenCalledOnce();
  await waitFor(() => expect(screen.getByLabelText("Username")).toHaveFocus());
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: "another-listener" } });
  expect(screen.queryByText("That username is taken. Try another.")).toBeNull();
});

it("reveals a password on request and resets it when changing auth modes", async () => {
  registration();
  enterPassword("a few unrelated words");
  fireEvent.click(screen.getByRole("button", { name: "Show password" }));
  expect(screen.getByLabelText("Password", { exact: true })).toHaveAttribute("type", "text");
  location.hash = "#login";
  await screen.findByRole("heading", { name: "Sign in to Viewer" });
  expect(document.title).toBe("Sign in — Maloja Viewer");
  expect(screen.getByLabelText("Password", { exact: true })).toHaveValue("");
  expect(screen.getByLabelText("Password", { exact: true })).toHaveAttribute("type", "password");
  expect(screen.queryByRole("meter")).toBeNull();
});

it("ignores an in-flight registration response after switching to sign-in", async () => {
  let finish!: (response: Response) => void;
  const fetcher = vi.fn((_input: string, _init?: RequestInit) => new Promise<Response>((resolve) => { finish = resolve; }));
  vi.stubGlobal("fetch", fetcher);
  const signedIn = registration();
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: "fixture-listener" } });
  enterPassword("a few unrelated words");
  fireEvent.click(screen.getByRole("button", { name: "Create account" }));
  expect(screen.getByRole("button", { name: "Creating account…" })).toBeDisabled();
  location.hash = "#login";
  await screen.findByRole("heading", { name: "Sign in to Viewer" });
  expect(fetcher.mock.calls[0][1]?.signal?.aborted).toBe(true);
  await act(async () => {
    finish(new Response(JSON.stringify({ username: "fixture-listener" }), { headers: { "content-type": "application/json" } }));
  });
  await waitFor(() => expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled());
  expect(signedIn).not.toHaveBeenCalled();
});

it("allows existing login credentials without applying registration rules", async () => {
  const profile = { username: "fixture-listener", is_admin: false, has_avatar: false, avatar_version: 0 };
  const fetcher = vi.fn(async () => new Response(JSON.stringify(profile), { headers: { "content-type": "application/json" } }));
  vi.stubGlobal("fetch", fetcher);
  const signedIn = vi.fn();
  render(<SignIn onSignedIn={signedIn} />);
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: profile.username } });
  enterPassword("legacy");
  fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await waitFor(() => expect(signedIn).toHaveBeenCalledWith(profile));
  expect(fetcher).toHaveBeenCalledWith("/api/v1/auth/login", expect.objectContaining({
    body: JSON.stringify({ username: profile.username, password: "legacy" }),
  }));
});

it("keeps administrator sign-in separate from registration and lets animation be paused", () => {
  history.replaceState(null, "", "/admin#register");
  render(<SignIn admin onSignedIn={vi.fn()} />);
  expect(screen.getByRole("heading", { name: "Administrator sign in" })).toBeVisible();
  expect(screen.queryByRole("meter")).toBeNull();
  expect(screen.queryByRole("link", { name: "Create an account" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Pause record animation" }));
  expect(document.querySelector(".auth-record-scene")).toHaveAttribute("data-paused", "true");
  expect(screen.getByRole("button", { name: "Play record animation" })).toBeVisible();
});
