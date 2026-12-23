import { useLayoutEffect, useReducer, useState, type FormEvent } from "react";
import { BrandMark, Icon } from "./icons";
import { LOCALES, type Locale } from "./i18n/messages";
import { loginMessages } from "./i18n/login";
import {
  initialPrefs,
  loadPersisted,
  persist,
  prefsReducer,
  type PrefsAction,
  type PrefsState,
  type Theme,
} from "./state/store";

function useLoginPreferences() {
  // Read the same preferences as AppShell. Opening the form alone should
  // never write defaults or overwrite an operator's existing choices.
  const [initial] = useState(() => ({ ...initialPrefs, ...loadPersisted() }));
  const [prefs, dispatch] = useReducer(prefsReducer, initial);
  const { locale, theme } = prefs;
  useLayoutEffect(() => {
    if (prefs !== initial) persist(prefs);
  }, [initial, prefs]);

  useLayoutEffect(() => {
    document.documentElement.lang = locale;
    document.documentElement.dataset.locale = locale;
  }, [locale]);

  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset.themePref = theme;
    if (theme !== "system") {
      root.dataset.theme = theme;
      return;
    }
    const media = window.matchMedia?.("(prefers-color-scheme: dark)");
    const update = () => {
      root.dataset.theme = media?.matches ? "dark" : "light";
    };
    update();
    media?.addEventListener?.("change", update);
    return () => media?.removeEventListener?.("change", update);
  }, [theme]);
  return [prefs, dispatch] as const;
}

function PreAuthSettings({
  prefs: { locale, theme },
  dispatch,
}: {
  prefs: Pick<PrefsState, "locale" | "theme">;
  dispatch: React.Dispatch<PrefsAction>;
}) {
  const labels = loginMessages[locale];
  return (
    <div
      className="pre-auth-settings"
      role="group"
      aria-label={labels.preferences}
    >
      <label className="pre-auth-row">
        <span aria-hidden="true">{labels.language}</span>
        <select
          name="language"
          aria-label={labels.language}
          value={locale}
          onChange={(e) =>
            dispatch({ type: "setLocale", locale: e.target.value as Locale })
          }
        >
          {LOCALES.map((l) => (
            <option key={l.id} value={l.id}>
              {l.label}
            </option>
          ))}
        </select>
      </label>
      <label className="pre-auth-row">
        <span aria-hidden="true">{labels.theme}</span>
        <select
          name="theme"
          aria-label={labels.theme}
          value={theme}
          onChange={(e) =>
            dispatch({ type: "setTheme", theme: e.target.value as Theme })
          }
        >
          <option value="system">{labels.system}</option>
          <option value="light">{labels.light}</option>
          <option value="dark">{labels.dark}</option>
        </select>
      </label>
    </div>
  );
}

type LoginFailureKey =
  | "tooManyAttempts"
  | "invalidCredentials"
  | "forbidden"
  | "requestRejected"
  | "passwordMismatch"
  | "invalidUsername"
  | "invalidResponse"
  | "unavailable";

class LoginFailure extends Error {
  constructor(readonly key: LoginFailureKey) {
    super(loginMessages.en[key]);
  }
}

export async function identityRequest(path: string, body: unknown, token = "") {
  const response = await fetch(`/api/v1/auth/${path}`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify(body),
    credentials: "omit",
    cache: "no-store",
    signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) {
    if (response.status === 429) throw new LoginFailure("tooManyAttempts");
    if (response.status === 401) throw new LoginFailure("invalidCredentials");
    if (response.status === 403) throw new LoginFailure("forbidden");
    throw new LoginFailure("requestRejected");
  }
  return response.json();
}

export function IdentityLogin({
  enroll,
  error,
  onConnect,
}: {
  enroll: boolean;
  error: string;
  onConnect: (token: string) => void;
}) {
  const [prefs, dispatch] = useLoginPreferences();
  const { locale } = prefs;
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [bootstrap, setBootstrap] = useState("");
  const [failure, setFailure] = useState<LoginFailureKey | null>(null);
  const [busy, setBusy] = useState(false);
  const [needsEnrollment, setNeedsEnrollment] = useState(enroll);
  const copy = loginMessages[locale];
  async function submit(event: FormEvent) {
    event.preventDefault();
    setFailure(null);
    if (needsEnrollment && password !== confirm) {
      setFailure("passwordMismatch");
      return;
    }
    // Mirrors the previously-attached HTML pattern. The regex is
    // evaluated here (not as an HTML attribute) so it does not run
    // through Chrome's /v (unicodeSets) parser, which rejects the
    // character class. See UD-002 in
    // docs/ui/V1_LIVE_QUALIFICATION_STATUS.md.
    if (!/^[a-z][a-z0-9._-]{0,47}$/.test(username)) {
      setFailure("invalidUsername");
      return;
    }
    setBusy(true);
    try {
      if (needsEnrollment) {
        await identityRequest("enroll", { username, password }, bootstrap);
        setNeedsEnrollment(false);
        setBootstrap("");
        setConfirm("");
      }
      const result = await identityRequest("login", { username, password });
      if (typeof result.token !== "string" || result.token.length !== 64)
        throw new LoginFailure("invalidResponse");
      setPassword("");
      onConnect(result.token);
    } catch (caught) {
      setFailure(caught instanceof LoginFailure ? caught.key : "unavailable");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="login-page">
      <div className="login-top">
        <div className="brand">
          <BrandMark />
          <span>
            DuckOS<small>{copy.tagline}</small>
          </span>
        </div>
        <PreAuthSettings prefs={prefs} dispatch={dispatch} />
      </div>
      <main className="login-content">
        <div className="login-story">
          <div className="eyebrow accent-text">{copy.eyebrow}</div>
          <h1>
            {needsEnrollment ? copy.enrollHeading : copy.loginHeading}
            <br />
            <span>{copy.privacy}</span>
          </h1>
          <p>{needsEnrollment ? copy.enrollIntro : copy.loginIntro}</p>
          <div className="login-caption">{copy.caption}</div>
        </div>
        <section className="login-card glass" aria-labelledby="identity-title">
          <div className="login-icon">
            <Icon name="lock" />
          </div>
          <div className="eyebrow">
            {needsEnrollment ? copy.enrollLabel : copy.loginLabel}
          </div>
          <h2 id="identity-title">
            {needsEnrollment ? copy.enrollTitle : copy.loginTitle}
          </h2>
          <form onSubmit={submit}>
            {needsEnrollment && (
              <>
                <label htmlFor="bootstrap">{copy.bootstrap}</label>
                <input
                  id="bootstrap"
                  type="password"
                  autoComplete="off"
                  value={bootstrap}
                  onChange={(e) => setBootstrap(e.target.value)}
                  required
                  disabled={busy}
                />
              </>
            )}
            <label htmlFor="username">{copy.username}</label>
            <input
              id="username"
              autoComplete="username"
              autoCapitalize="none"
              spellCheck={false}
              // Removed the HTML `pattern=` attribute: Chrome 153
              // evaluates the attribute with the /v (unicodeSets)
              // flag and rejects `[a-z][a-z0-9._-]{0,47}` with
              // "Invalid character in character class", which logs
              // a console error per login attempt and confuses AT.
              // The same rule is enforced by JS in submit() below.
              // See UD-002 in docs/ui/V1_LIVE_QUALIFICATION_STATUS.md.
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              required
              disabled={busy}
            />
            <label htmlFor="password">{copy.password}</label>
            <input
              id="password"
              type="password"
              autoComplete={
                needsEnrollment ? "new-password" : "current-password"
              }
              minLength={needsEnrollment ? 15 : undefined}
              maxLength={128}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              disabled={busy}
            />
            {needsEnrollment && (
              <>
                <label htmlFor="confirm">{copy.confirm}</label>
                <input
                  id="confirm"
                  type="password"
                  autoComplete="new-password"
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                  required
                  disabled={busy}
                />
                <p className="token-help">{copy.passwordHelp}</p>
              </>
            )}
            {(failure || error) && (
              <div className="login-error" role="alert">
                {failure ? copy[failure] : error}
              </div>
            )}
            <button
              className="button button-primary"
              type="submit"
              disabled={busy}
            >
              {busy
                ? copy.authenticating
                : needsEnrollment
                  ? copy.createOwner
                  : copy.openWorkspace}
              <Icon name="arrow" />
            </button>
          </form>
          <div className="token-help">
            <Icon name="lock" />
            <span>{copy.sessionHelp}</span>
          </div>
        </section>
      </main>
    </div>
  );
}
