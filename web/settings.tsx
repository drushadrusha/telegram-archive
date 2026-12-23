import React, { useEffect, useState } from "react";
import { Settings as SettingsIcon, Check, Save, Sparkles, Mic, LockKeyhole } from "lucide-react";
import { api, setMiniAppAuthToken } from "./api";
import { Wallpaper, readWallpaper } from "./wallpaper";

type SpeechStats = {
  done: number;
  queued: number;
  failed: number;
  pending: number;
};

type AppSettings = {
  whisperUrl: string;
  whisperEnv: string;
  translator: string;
  autoTranscribe: boolean;
  speechStats: SpeechStats;
  llmUrl: string;
  llmEnv: string;
  llmModel: string;
  hasLlmApiKey: boolean;
  basicAuthEnabled: boolean;
  basicAuthUser: string;
  hasBasicAuthPass: boolean;
  basicAuthEnvLocked: boolean;
};

export function SettingsApp() {
  const [whisperUrl, setWhisperUrl] = useState("");
  const [whisperEnv, setWhisperEnv] = useState("");
  const [translator, setTranslator] = useState("mymemory");
  const [autoTranscribe, setAutoTranscribe] = useState(false);
  const [stats, setStats] = useState<SpeechStats | null>(null);
  const [llmUrl, setLlmUrl] = useState("");
  const [llmEnv, setLlmEnv] = useState("");
  const [llmModel, setLlmModel] = useState("");
  const [llmApiKey, setLlmApiKey] = useState("");
  const [hasLlmApiKey, setHasLlmApiKey] = useState(false);
  const [keyDirty, setKeyDirty] = useState(false);
  const [basicAuthEnabled, setBasicAuthEnabled] = useState(false);
  const [basicAuthUser, setBasicAuthUser] = useState("");
  const [basicAuthPass, setBasicAuthPass] = useState("");
  const [hasBasicAuthPass, setHasBasicAuthPass] = useState(false);
  const [basicAuthEnvLocked, setBasicAuthEnvLocked] = useState(false);
  const [passDirty, setPassDirty] = useState(false);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [queueBusy, setQueueBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const [wallpaper] = useState(readWallpaper);

  useEffect(() => {
    api<AppSettings>("settings/app")
      .then((res) => {
        setWhisperUrl(res.whisperUrl || "");
        setWhisperEnv(res.whisperEnv || "");
        setTranslator(res.translator || "mymemory");
        setAutoTranscribe(Boolean(res.autoTranscribe));
        setStats(res.speechStats || null);
        setLlmUrl(res.llmUrl || "");
        setLlmEnv(res.llmEnv || "");
        setLlmModel(res.llmModel || "");
        setHasLlmApiKey(Boolean(res.hasLlmApiKey));
        setBasicAuthEnabled(Boolean(res.basicAuthEnabled));
        setBasicAuthUser(res.basicAuthUser || "");
        setHasBasicAuthPass(Boolean(res.hasBasicAuthPass));
        setBasicAuthEnvLocked(Boolean(res.basicAuthEnvLocked));
      })
      .catch((e) => setError((e as Error).message))
      .finally(() => setLoading(false));
  }, []);

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setStatus("");
    setError("");
    try {
      const saved = await api<{ mauth?: string } | boolean>("settings/app", {
        whisperUrl: whisperUrl.trim(),
        translator,
        autoTranscribe,
        llmUrl: llmUrl.trim(),
        llmModel: llmModel.trim(),
        llmApiKey: keyDirty ? llmApiKey.trim() : "__KEEP__",
        basicAuthEnabled,
        basicAuthUser: basicAuthUser.trim(),
        basicAuthPass: passDirty ? basicAuthPass : "__KEEP__",
      });
      if (saved && typeof saved === "object" && saved.mauth) {
        setMiniAppAuthToken(saved.mauth);
      } else if (!basicAuthEnabled) {
        setMiniAppAuthToken("");
      }
      if (keyDirty) {
        setHasLlmApiKey(Boolean(llmApiKey.trim()));
        setKeyDirty(false);
        setLlmApiKey("");
      }
      if (passDirty) {
        setHasBasicAuthPass(Boolean(basicAuthPass));
        setPassDirty(false);
        setBasicAuthPass("");
      }
      const fresh = await api<AppSettings>("settings/app");
      setStats(fresh.speechStats || null);
      setStatus("Saved");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function transcribeAll() {
    setQueueBusy(true);
    setError("");
    setStatus("");
    try {
      const res = await api<{ queued: number; stats: SpeechStats }>(
        "speech/enqueue-all",
        {},
      );
      setStats(res.stats);
      setStatus(
        res.queued > 0
          ? `Queued ${res.queued} voice/video messages`
          : "All voice & video messages are already queued or done",
      );
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setQueueBusy(false);
    }
  }

  return (
    <>
      <Wallpaper value={wallpaper} />
      <div className="importerShell">
        <div className="importerPanel">
          <div className="importerScroll accountPage">
            <div className="accountHero">
              <div className="emblem">
                <SettingsIcon />
              </div>
              <h2>Settings</h2>
              <p>Configure transcription, AI search, and translation.</p>
            </div>

            {loading ? (
              <p className="storyStatus">Loading settings…</p>
            ) : (
              <form
                className="credentials"
                onSubmit={save}
                style={{ padding: "0 16px 24px" }}
              >
                <label>
                  Whisper API URL
                  <input
                    type="url"
                    name="whisperUrl"
                    placeholder={whisperEnv || "http://whisper:8080/inference"}
                    value={whisperUrl}
                    onChange={(e) => {
                      setWhisperUrl(e.target.value);
                      setStatus("");
                    }}
                    spellCheck={false}
                    autoComplete="off"
                  />
                </label>
                <small>
                  Leave empty to use default
                  {whisperEnv ? ` (${whisperEnv})` : " (disabled)"}.
                </small>

                <label
                  style={{
                    marginTop: 14,
                    display: "flex",
                    flexDirection: "row",
                    alignItems: "center",
                    gap: 10,
                    cursor: "pointer",
                  }}
                >
                  <input
                    type="checkbox"
                    checked={autoTranscribe}
                    onChange={(e) => {
                      setAutoTranscribe(e.target.checked);
                      setStatus("");
                    }}
                    style={{ width: 18, height: 18, margin: 0 }}
                  />
                  <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                    <Mic size={16} />
                    Auto-transcribe all voice &amp; video messages
                  </span>
                </label>
                {stats && (
                  <small>
                    Done: {stats.done} · Queued: {stats.queued} · Pending:{" "}
                    {stats.pending} · Failed: {stats.failed}
                  </small>
                )}
                <button
                  type="button"
                  disabled={queueBusy}
                  onClick={transcribeAll}
                  style={{
                    marginTop: 6,
                    padding: "8px 12px",
                    borderRadius: 10,
                    border: "1px solid var(--edge)",
                    background: "var(--hover)",
                    color: "var(--ink)",
                    fontSize: "0.9rem",
                    cursor: "pointer",
                  }}
                >
                  {queueBusy ? "Queueing…" : "Transcribe all pending now"}
                </button>

                <div
                  style={{
                    marginTop: 18,
                    paddingTop: 14,
                    borderTop: "1px solid var(--edge)",
                    display: "flex",
                    flexDirection: "column",
                    gap: 8,
                  }}
                >
                  <b
                    style={{
                      display: "inline-flex",
                      alignItems: "center",
                      gap: 6,
                      fontSize: "0.95rem",
                    }}
                  >
                    <Sparkles size={16} /> Archive AI (@archive_ai_bot)
                  </b>
                  <label>
                    LLM API URL (OpenAI-compatible / Ollama)
                    <input
                      type="url"
                      name="llmUrl"
                      placeholder={llmEnv || "http://host.docker.internal:11434/v1"}
                      value={llmUrl}
                      onChange={(e) => {
                        setLlmUrl(e.target.value);
                        setStatus("");
                      }}
                      spellCheck={false}
                      autoComplete="off"
                    />
                  </label>
                  <label>
                    Model
                    <input
                      type="text"
                      name="llmModel"
                      placeholder="llama3.2 / qwen2.5 / gpt-4o-mini"
                      value={llmModel}
                      onChange={(e) => {
                        setLlmModel(e.target.value);
                        setStatus("");
                      }}
                      spellCheck={false}
                      autoComplete="off"
                    />
                  </label>
                  <label>
                    API Key (optional)
                    <input
                      type="password"
                      name="llmApiKey"
                      placeholder={hasLlmApiKey ? "•••••••• (saved)" : "sk-..."}
                      value={llmApiKey}
                      onChange={(e) => {
                        setLlmApiKey(e.target.value);
                        setKeyDirty(true);
                        setStatus("");
                      }}
                      autoComplete="new-password"
                    />
                  </label>
                  <small>
                    Leave LLM URL empty to use instant FTS5 + Whisper search
                    without an external model.
                  </small>
                </div>

                <label style={{ marginTop: 14 }}>
                  Translator
                  <select
                    name="translator"
                    value={translator}
                    onChange={(e) => {
                      setTranslator(e.target.value);
                      setStatus("");
                    }}
                    style={{
                      width: "100%",
                      padding: "10px 12px",
                      borderRadius: 10,
                      border: "1px solid var(--edge)",
                      background: "var(--hover)",
                      color: "var(--ink)",
                      fontSize: "0.95rem",
                    }}
                  >
                    <option value="mymemory">
                      MyMemory (api.mymemory.translated.net)
                    </option>
                  </select>
                </label>
                <small>
                  Used for translating messages inside Telegram Web via{" "}
                  <code>messages.translateText</code>.
                </small>

                <div
                  style={{
                    marginTop: 18,
                    paddingTop: 14,
                    borderTop: "1px solid var(--edge)",
                    display: "flex",
                    flexDirection: "column",
                    gap: 8,
                  }}
                >
                  <b
                    style={{
                      display: "inline-flex",
                      alignItems: "center",
                      gap: 6,
                      fontSize: "0.95rem",
                    }}
                  >
                    <LockKeyhole size={16} /> HTTP Basic Auth
                  </b>
                  <label
                    style={{
                      display: "flex",
                      flexDirection: "row",
                      alignItems: "center",
                      gap: 10,
                      cursor: basicAuthEnvLocked ? "not-allowed" : "pointer",
                    }}
                  >
                    <input
                      type="checkbox"
                      checked={basicAuthEnabled}
                      disabled={basicAuthEnvLocked}
                      onChange={(e) => {
                        setBasicAuthEnabled(e.target.checked);
                        setStatus("");
                      }}
                      style={{ width: 18, height: 18, margin: 0 }}
                    />
                    <span>Enable HTTP Basic Auth</span>
                  </label>
                  <label>
                    Username
                    <input
                      type="text"
                      name="basicAuthUser"
                      placeholder="admin"
                      value={basicAuthUser}
                      disabled={basicAuthEnvLocked}
                      onChange={(e) => {
                        setBasicAuthUser(e.target.value);
                        setStatus("");
                      }}
                      autoComplete="off"
                      spellCheck={false}
                    />
                  </label>
                  <label>
                    Password
                    <input
                      type="password"
                      name="basicAuthPass"
                      minLength={passDirty && basicAuthPass.length > 0 ? 8 : undefined}
                      placeholder={
                        hasBasicAuthPass
                          ? "•••••••• (saved)"
                          : "Choose a password (8+ characters)"
                      }
                      value={basicAuthPass}
                      disabled={basicAuthEnvLocked}
                      onChange={(e) => {
                        setBasicAuthPass(e.target.value);
                        setPassDirty(true);
                        setStatus("");
                      }}
                      autoComplete="new-password"
                    />
                  </label>
                  <small>
                    {basicAuthEnvLocked
                      ? "Managed via BASIC_AUTH_USER / BASIC_AUTH_PASS environment variables."
                      : "Disabled by default. Minimum 8 characters, stored hashed with Argon2id; changing credentials revokes existing sessions. Always use HTTPS behind a reverse proxy when exposing outside localhost."}
                  </small>
                </div>

                {error && (
                  <p role="alert" className="error">
                    {error}
                  </p>
                )}
                {status && (
                  <p
                    role="status"
                    style={{
                      color: "#218848",
                      fontSize: "0.9rem",
                      display: "flex",
                      alignItems: "center",
                      gap: 6,
                      margin: 0,
                    }}
                  >
                    <Check size={16} /> {status}
                  </p>
                )}

                <button disabled={busy} className="primary" style={{ marginTop: 8 }}>
                  <Save size={18} />
                  {busy ? "Saving…" : "Save settings"}
                </button>
              </form>
            )}
          </div>
        </div>
      </div>
    </>
  );
}
