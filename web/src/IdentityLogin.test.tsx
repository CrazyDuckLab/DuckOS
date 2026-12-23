import {
  fireEvent,
  render,
  screen,
  waitFor,
  cleanup,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { StrictMode } from "react";
import { App } from "./App";
import { IdentityLogin } from "./IdentityLogin";
import { Startup } from "./Startup";
import { loginMessages } from "./i18n/login";
import { initialPrefs, loadPersisted, persist } from "./state/store";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  sessionStorage.clear();
});
const response = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });

describe("local identity", () => {
  it("carries login choices into the workspace and preserves other preferences", async () => {
    persist({ ...initialPrefs, mode: "easy", sidebarCollapsed: true });
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(response({ token: "a".repeat(64) }))
        .mockImplementation(async () => response({}, 503)),
    );
    const { container } = render(<App identityMode="login" />);
    fireEvent.change(screen.getByLabelText("Username"), {
      target: { value: "owner" },
    });
    fireEvent.change(screen.getByLabelText("Password"), {
      target: { value: "Synthetic UI password 42!" },
    });
    fireEvent.change(screen.getByLabelText("Language"), {
      target: { value: "ru" },
    });
    fireEvent.change(screen.getByLabelText(loginMessages.ru.theme), {
      target: { value: "dark" },
    });
    expect(loadPersisted()).toEqual({
      locale: "ru",
      theme: "dark",
      mode: "easy",
      sidebarCollapsed: true,
    });
    expect(localStorage.length).toBe(1);
    expect(localStorage.getItem("duckos.v1.prefs.v1")).not.toContain(
      "password",
    );
    fireEvent.click(
      screen.getByRole("button", { name: loginMessages.ru.openWorkspace }),
    );
    await waitFor(() => {
      const shell = container.querySelector(".duck-shell");
      expect(shell).toHaveAttribute("data-locale", "ru");
      expect(shell).toHaveAttribute("data-theme", "dark");
    });
    expect(document.documentElement.lang).toBe("ru");
  });

  it("uses previous login settings only until workspace choices exist", () => {
    localStorage.setItem("duckos.locale", "de");
    localStorage.setItem("duckos.theme", "dark");
    const view = render(<IdentityLogin enroll error="" onConnect={vi.fn()} />);
    expect(screen.getByLabelText(loginMessages.de.language)).toHaveValue("de");
    fireEvent.change(screen.getByLabelText(loginMessages.de.language), {
      target: { value: "es" },
    });
    view.unmount();
    render(<IdentityLogin enroll={false} error="" onConnect={vi.fn()} />);
    expect(screen.getByLabelText(loginMessages.es.language)).toHaveValue("es");
    expect(screen.getByLabelText(loginMessages.es.theme)).toHaveValue("dark");
    expect(document.documentElement.lang).toBe("es");
  });

  it("keeps settings in this tab when browser storage is blocked", () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("storage blocked");
      },
      setItem: () => {
        throw new Error("storage blocked");
      },
    });
    try {
      render(<IdentityLogin enroll error="" onConnect={vi.fn()} />);
      fireEvent.change(screen.getByLabelText("Theme"), {
        target: { value: "dark" },
      });
      expect(loadPersisted()?.theme).toBe("dark");
    } finally {
      vi.unstubAllGlobals();
      persist(initialPrefs);
    }
  });

  it("tracks the system theme only while selected and releases its listener", () => {
    const listeners = new Set<() => void>();
    const media = {
      matches: false,
      addEventListener: (_: string, fn: () => void) => listeners.add(fn),
      removeEventListener: (_: string, fn: () => void) => listeners.delete(fn),
    };
    vi.stubGlobal("matchMedia", () => media);
    const view = render(
      <StrictMode>
        <IdentityLogin enroll error="" onConnect={vi.fn()} />
      </StrictMode>,
    );
    const theme = screen.getByLabelText("Theme");
    fireEvent.change(screen.getByLabelText("Username"), {
      target: { value: "owner" },
    });
    expect(listeners.size).toBe(1);
    media.matches = true;
    listeners.forEach((notify) => notify());
    expect(document.documentElement.dataset.theme).toBe("dark");
    fireEvent.change(theme, { target: { value: "light" } });
    expect(listeners.size).toBe(0);
    expect(document.documentElement.dataset.theme).toBe("light");
    fireEvent.change(theme, { target: { value: "system" } });
    expect(listeners.size).toBe(1);
    expect(document.documentElement.dataset.theme).toBe("dark");
    view.unmount();
    expect(listeners.size).toBe(0);
  });

  it("enrolls before login and keeps credentials out of browser storage", async () => {
    const fetcher = vi
      .fn()
      .mockResolvedValueOnce(response({ id: "test-owner" }, 201))
      .mockResolvedValueOnce(response({ token: "a".repeat(64) }));
    vi.stubGlobal("fetch", fetcher);
    const connected = vi.fn();
    render(<IdentityLogin enroll error="" onConnect={connected} />);
    fireEvent.change(screen.getByLabelText("Installation bootstrap token"), {
      target: { value: "synthetic-bootstrap" },
    });
    fireEvent.change(screen.getByLabelText("Username"), {
      target: { value: "owner" },
    });
    fireEvent.change(screen.getByLabelText("Password", { exact: true }), {
      target: { value: "Synthetic UI password 42!" },
    });
    fireEvent.change(screen.getByLabelText("Confirm password"), {
      target: { value: "Synthetic UI password 42!" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Create Owner/ }));
    await waitFor(() => expect(connected).toHaveBeenCalledWith("a".repeat(64)));
    expect(fetcher.mock.calls[0][0]).toBe("/api/v1/auth/enroll");
    expect(fetcher.mock.calls[1][0]).toBe("/api/v1/auth/login");
    expect(localStorage.length).toBe(0);
    expect(sessionStorage.length).toBe(0);
  });
  it("does not submit mismatched enrollment passwords", () => {
    const fetcher = vi.fn();
    vi.stubGlobal("fetch", fetcher);
    render(<IdentityLogin enroll error="" onConnect={vi.fn()} />);
    fireEvent.change(screen.getByLabelText("Password", { exact: true }), {
      target: { value: "Synthetic UI password 42!" },
    });
    fireEvent.submit(
      screen.getByRole("button", { name: /Create Owner/ }).closest("form")!,
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Passwords do not match",
    );
    expect(fetcher).not.toHaveBeenCalled();
  });
  it("shows rate limiting without reflecting server credential data", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(response({ password: "must not reflect" }, 429)),
    );
    render(<IdentityLogin enroll={false} error="" onConnect={vi.fn()} />);
    fireEvent.change(screen.getByLabelText("Username"), {
      target: { value: "owner" },
    });
    fireEvent.change(screen.getByLabelText("Password", { exact: true }), {
      target: { value: "Synthetic UI password 42!" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Open workspace" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Too many attempts",
    );
    expect(screen.queryByText("must not reflect")).not.toBeInTheDocument();
  });
  it("selects enrollment from real server capability response", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(
          response({ mode: "local-sessions", enrolled: false }),
        ),
    );
    render(<Startup />);
    expect(
      await screen.findByRole("heading", { name: "Create your Owner" }),
    ).toBeInTheDocument();
  });
  it("does not downgrade on identity service failure", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response({}, 503)));
    render(<Startup />);
    expect(
      await screen.findByText(/No fallback credentials/),
    ).toBeInTheDocument();
    expect(
      screen.queryByLabelText("Administrator token"),
    ).not.toBeInTheDocument();
  });
});
