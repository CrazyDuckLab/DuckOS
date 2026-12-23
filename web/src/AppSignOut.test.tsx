import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { App } from "./App";

const sessionKey = "duckos.v1.session.v1";
const session = "c".repeat(64);

afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
});

function fakeApi(revoke: () => Promise<Response>) {
  const logout = vi.fn((_options: RequestInit) => revoke());
  vi.stubGlobal("fetch", async (url: string, options: RequestInit) => {
    if (url === "/api/v1/auth/enroll")
      return Response.json({}, { status: 201 });
    if (url === "/api/v1/auth/login") return Response.json({ token: session });
    if (url === "/api/v1/auth/logout") return logout(options);
    return Response.json({}, { status: 503 });
  });
  return logout;
}

function expectSignedOut() {
  expect(sessionStorage.getItem(sessionKey)).toBeNull();
  expect(screen.getByLabelText("Username")).toHaveValue("");
  expect(screen.getByLabelText("Password")).toHaveValue("");
  expect(screen.queryByLabelText("Installation bootstrap token")).toBeNull();
}

it("revokes the owner session and returns to login after enrollment", async () => {
  const logout = fakeApi(async () => Response.json({ ok: true }));
  render(<App identityMode="enroll" />);
  for (const [label, value] of [
    ["Installation bootstrap token", "synthetic-bootstrap"],
    ["Username", "owner"],
    ["Password", "Synthetic UI password 42!"],
    ["Confirm password", "Synthetic UI password 42!"],
  ]) {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  }
  fireEvent.click(screen.getByRole("button", { name: /Create Owner/ }));
  const end = await screen.findByRole("button", { name: "End session" });
  expect(sessionStorage.getItem(sessionKey)).toBe(session);
  fireEvent.click(end);
  expectSignedOut();
  expect(logout).toHaveBeenCalledTimes(1);
  expect(logout).toHaveBeenCalledWith(
    expect.objectContaining({
      method: "POST",
      headers: expect.objectContaining({ Authorization: "Bearer " + session }),
      body: "{}",
    }),
  );
});

it("clears the tab immediately even if revocation stalls and then fails", async () => {
  let disconnect!: (error: Error) => void;
  const pending = new Promise<Response>((_, reject) => {
    disconnect = reject;
  });
  const logout = fakeApi(() => pending);
  sessionStorage.setItem(sessionKey, session);
  render(<App identityMode="login" />);
  fireEvent.click(screen.getByRole("button", { name: "End session" }));
  expectSignedOut();
  expect(logout).toHaveBeenCalledTimes(1);
  await act(async () => disconnect(new Error("offline")));
  expectSignedOut();
});

it("does not submit a legacy administrator token for session revocation", () => {
  const logout = fakeApi(async () => Response.json({}));
  sessionStorage.setItem(sessionKey, "synthetic-legacy-token");
  render(<App identityMode="legacy" />);
  fireEvent.click(screen.getByRole("button", { name: "End session" }));
  expect(sessionStorage.getItem(sessionKey)).toBeNull();
  expect(screen.getByLabelText("Administrator token")).toHaveValue("");
  expect(logout).not.toHaveBeenCalled();
});
