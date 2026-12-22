import React, { useEffect, useState } from "react";
import { Settings as SettingsIcon, Check, Save } from "lucide-react";
import { api } from "./api";
import { Wallpaper, readWallpaper } from "./wallpaper";

type AppSettings = {
  whisperUrl: string;
  whisperEnv: string;
  translator: string;
};

export function SettingsApp() {
  const [whisperUrl, setWhisperUrl] = useState("");
  const [whisperEnv, setWhisperEnv] = useState("");
  const [translator, setTranslator] = useState("mymemory");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const [wallpaper] = useState(readWallpaper);

  useEffect(() => {
    api<AppSettings>("settings/app")
      .then((res) => {
        setWhisperUrl(res.whisperUrl || "");
        setWhisperEnv(res.whisperEnv || "");
        setTranslator(res.translator || "mymemory");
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
      await api("settings/app", {
        whisperUrl: whisperUrl.trim(),
        translator,
      });
      setStatus("Saved");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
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
              <p>Configure transcription and translation services.</p>
            </div>

            {loading ? (
              <p className="storyStatus">Loading settings…</p>
            ) : (
              <form className="credentials" onSubmit={save} style={{ padding: "0 16px 20px" }}>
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

                <label style={{ marginTop: 12 }}>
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
