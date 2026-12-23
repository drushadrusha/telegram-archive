import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Check,
  ChevronRight,
  Eye,
  EyeOff,
  Languages,
  LockKeyhole,
  Mic,
  RefreshCw,
  RotateCcw,
  Save,
  Sparkles,
  Trash2,
} from "lucide-react";
import { api, setMiniAppAuthToken } from "./api";
import { Loading } from "./loading";
import {
  telegramClose,
  useTelegramBackButton,
  useTelegramMainButton,
  useTelegramWebAppTheme,
} from "./telegramWebApp";
import { Wallpaper, readWallpaper } from "./wallpaper";
import s from "./settings.module.css";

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

type Snapshot = {
  whisperUrl: string;
  autoTranscribe: boolean;
  llmUrl: string;
  llmModel: string;
  basicAuthEnabled: boolean;
  basicAuthUser: string;
};

type ProbeState = { ok: boolean; message: string } | null;
type Section = null | "transcription" | "ai" | "translation" | "security";

export function SettingsApp() {
  useTelegramWebAppTheme();
  const [section, setSection] = useState<Section>(null);
  useTelegramBackButton(() => {
    if (section !== null) setSection(null);
    else telegramClose();
  });

  const [wallpaper] = useState(readWallpaper);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");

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
  const [showLlmKey, setShowLlmKey] = useState(false);

  const [basicAuthEnabled, setBasicAuthEnabled] = useState(false);
  const [basicAuthUser, setBasicAuthUser] = useState("");
  const [basicAuthPass, setBasicAuthPass] = useState("");
  const [hasBasicAuthPass, setHasBasicAuthPass] = useState(false);
  const [basicAuthEnvLocked, setBasicAuthEnvLocked] = useState(false);
  const [passDirty, setPassDirty] = useState(false);
  const [showBasicPass, setShowBasicPass] = useState(false);

  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);

  const [busy, setBusy] = useState(false);
  const [saveMsg, setSaveMsg] = useState("");
  const [saveError, setSaveError] = useState("");

  const [queueBusy, setQueueBusy] = useState(false);
  const [confirmQueue, setConfirmQueue] = useState(false);
  const [queueMsg, setQueueMsg] = useState("");
  const [queueError, setQueueError] = useState("");

  const [pollError, setPollError] = useState(false);
  const pollFailCount = useRef(0);

  const [whisperProbe, setWhisperProbe] = useState<ProbeState>(null);
  const [whisperProbing, setWhisperProbing] = useState(false);
  const [llmProbe, setLlmProbe] = useState<ProbeState>(null);
  const [llmProbing, setLlmProbing] = useState(false);

  const applyLoaded = useCallback((res: AppSettings) => {
    const snap: Snapshot = {
      whisperUrl: res.whisperUrl || "",
      autoTranscribe: Boolean(res.autoTranscribe),
      llmUrl: res.llmUrl || "",
      llmModel: res.llmModel || "",
      basicAuthEnabled: Boolean(res.basicAuthEnabled),
      basicAuthUser: res.basicAuthUser || "",
    };
    setSnapshot(snap);
    setWhisperUrl(snap.whisperUrl);
    setWhisperEnv(res.whisperEnv || "");
    setTranslator(res.translator || "mymemory");
    setAutoTranscribe(snap.autoTranscribe);
    setStats(res.speechStats || null);
    setLlmUrl(snap.llmUrl);
    setLlmEnv(res.llmEnv || "");
    setLlmModel(snap.llmModel);
    setHasLlmApiKey(Boolean(res.hasLlmApiKey));
    setKeyDirty(false);
    setLlmApiKey("");
    setBasicAuthEnabled(snap.basicAuthEnabled);
    setBasicAuthUser(snap.basicAuthUser);
    setHasBasicAuthPass(Boolean(res.hasBasicAuthPass));
    setBasicAuthEnvLocked(Boolean(res.basicAuthEnvLocked));
    setPassDirty(false);
    setBasicAuthPass("");
  }, []);

  const loadSettings = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      const res = await api<AppSettings>("settings/app");
      applyLoaded(res);
    } catch (e) {
      setLoadError((e as Error).message || "Could not load settings.");
    } finally {
      setLoading(false);
    }
  }, [applyLoaded]);

  useEffect(() => {
    void loadSettings();
  }, [loadSettings]);

  const refreshStats = useCallback(async () => {
    try {
      const res = await api<AppSettings>("settings/app");
      if (res.speechStats) setStats(res.speechStats);
      pollFailCount.current = 0;
      setPollError(false);
    } catch {
      pollFailCount.current += 1;
      if (pollFailCount.current >= 2) setPollError(true);
    }
  }, []);

  useEffect(() => {
    if (!stats || stats.queued <= 0) return;
    const id = setInterval(() => {
      void refreshStats();
    }, 3000);
    return () => clearInterval(id);
  }, [stats?.queued, refreshStats]);

  const isDirty = useMemo(() => {
    if (!snapshot) return false;
    return (
      whisperUrl !== snapshot.whisperUrl ||
      autoTranscribe !== snapshot.autoTranscribe ||
      llmUrl !== snapshot.llmUrl ||
      llmModel !== snapshot.llmModel ||
      keyDirty ||
      basicAuthEnabled !== snapshot.basicAuthEnabled ||
      basicAuthUser !== snapshot.basicAuthUser ||
      passDirty
    );
  }, [
    snapshot,
    whisperUrl,
    autoTranscribe,
    llmUrl,
    llmModel,
    keyDirty,
    basicAuthEnabled,
    basicAuthUser,
    passDirty,
  ]);

  const authWillChange = useMemo(() => {
    if (!snapshot || basicAuthEnvLocked) return false;
    return (
      basicAuthEnabled !== snapshot.basicAuthEnabled ||
      basicAuthUser.trim() !== snapshot.basicAuthUser ||
      (passDirty && basicAuthPass.length > 0)
    );
  }, [snapshot, basicAuthEnvLocked, basicAuthEnabled, basicAuthUser, passDirty, basicAuthPass]);

  useEffect(() => {
    if (!isDirty) return;
    const handler = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", handler);
    return () => window.removeEventListener("beforeunload", handler);
  }, [isDirty]);

  const discardChanges = useCallback(() => {
    if (!snapshot) return;
    setWhisperUrl(snapshot.whisperUrl);
    setAutoTranscribe(snapshot.autoTranscribe);
    setLlmUrl(snapshot.llmUrl);
    setLlmModel(snapshot.llmModel);
    setKeyDirty(false);
    setLlmApiKey("");
    setBasicAuthEnabled(snapshot.basicAuthEnabled);
    setBasicAuthUser(snapshot.basicAuthUser);
    setPassDirty(false);
    setBasicAuthPass("");
    setSaveError("");
    setSaveMsg("");
  }, [snapshot]);

  const save = useCallback(async () => {
    setSaveMsg("");
    setSaveError("");

    if (!basicAuthEnvLocked && basicAuthEnabled) {
      if (!basicAuthUser.trim()) {
        setSaveError("Enter a username before enabling HTTP Basic Auth.");
        return;
      }
      if (passDirty) {
        if (basicAuthPass.trim().length < 8) {
          setSaveError("Basic Auth password must be at least 8 non-space characters.");
          return;
        }
      } else if (!hasBasicAuthPass) {
        setSaveError("Set a password (8+ characters) before enabling HTTP Basic Auth.");
        return;
      }
    } else if (!basicAuthEnvLocked && passDirty && basicAuthPass.length > 0) {
      if (basicAuthPass.trim().length < 8) {
        setSaveError("Basic Auth password must be at least 8 non-space characters.");
        return;
      }
    }

    setBusy(true);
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
      } else if (!basicAuthEnabled && !basicAuthEnvLocked) {
        setMiniAppAuthToken("");
      }
      const nextSnap: Snapshot = {
        whisperUrl: whisperUrl.trim(),
        autoTranscribe,
        llmUrl: llmUrl.trim(),
        llmModel: llmModel.trim(),
        basicAuthEnabled,
        basicAuthUser: basicAuthUser.trim(),
      };
      setSnapshot(nextSnap);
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
      void refreshStats();
      setSaveMsg("Settings saved");
    } catch (err) {
      setSaveError((err as Error).message || "Could not save settings.");
    } finally {
      setBusy(false);
    }
  }, [
    basicAuthEnvLocked,
    basicAuthEnabled,
    basicAuthUser,
    basicAuthPass,
    passDirty,
    hasBasicAuthPass,
    whisperUrl,
    translator,
    autoTranscribe,
    llmUrl,
    llmModel,
    keyDirty,
    llmApiKey,
    refreshStats,
  ]);

  useTelegramMainButton(isDirty && !loading && !loadError, "Save settings", busy, () => {
    void save();
  });

  async function runEnqueueAll() {
    setConfirmQueue(false);
    setQueueBusy(true);
    setQueueError("");
    setQueueMsg("");
    try {
      const res = await api<{ queued: number; stats: SpeechStats }>(
        "speech/enqueue-all",
        {},
      );
      setStats(res.stats);
      setQueueMsg(
        res.queued > 0
          ? `Queued ${res.queued} voice/video messages.`
          : "All voice and video messages are already queued or done.",
      );
    } catch (err) {
      setQueueError((err as Error).message || "Could not queue transcription.");
    } finally {
      setQueueBusy(false);
    }
  }

  async function runRetryFailed() {
    setQueueBusy(true);
    setQueueError("");
    setQueueMsg("");
    try {
      const res = await api<{ queued: number; stats: SpeechStats }>(
        "speech/retry-failed",
        {},
      );
      setStats(res.stats);
      setQueueMsg(
        res.queued > 0
          ? `Re-queued ${res.queued} failed messages.`
          : "No failed messages to retry.",
      );
    } catch (err) {
      setQueueError((err as Error).message || "Could not retry failed items.");
    } finally {
      setQueueBusy(false);
    }
  }

  async function testConnection(kind: "whisper" | "llm") {
    const isWhisper = kind === "whisper";
    const setProbing = isWhisper ? setWhisperProbing : setLlmProbing;
    const setProbe = isWhisper ? setWhisperProbe : setLlmProbe;
    const url = (isWhisper ? whisperUrl : llmUrl).trim();
    setProbing(true);
    setProbe(null);
    try {
      const res = await api<{ ok: boolean; message: string }>(
        "settings/test-connection",
        { key: kind, value: url },
      );
      setProbe({ ok: res.ok, message: res.message });
    } catch (err) {
      setProbe({ ok: false, message: (err as Error).message });
    } finally {
      setProbing(false);
    }
  }

  const total = stats ? stats.done + stats.queued + stats.pending + stats.failed : 0;
  const donePct = stats && total > 0 ? Math.round((stats.done / total) * 100) : 0;
  const pct = (n: number) => (total > 0 ? `${(n / total) * 100}%` : "0%");

  return (
    <>
      <Wallpaper value={wallpaper} />
      <div className="importerShell">
        <div className="importerPanel">
          <div className={s.shell}>
            <div className={s.scroll}>
              {loading ? (
                <div role="status" aria-live="polite">
                  <Loading>Loading settings…</Loading>
                </div>
              ) : loadError ? (
                <div className={s.errorCard} role="alert">
                  <p className={s.errText}>
                    <AlertTriangle size={16} />
                    {loadError}
                  </p>
                  <button
                    type="button"
                    className={s.secondary}
                    onClick={() => void loadSettings()}
                  >
                    <RefreshCw size={16} />
                    Retry
                  </button>
                </div>
              ) : (
                <form
                  className={s.form}
                  onSubmit={(e) => {
                    e.preventDefault();
                    void save();
                  }}
                >
                  {section === null && (
                    <div className={s.menuCard} role="navigation" aria-label="Settings sections">
                      <button
                        type="button"
                        className={s.menuRow}
                        onClick={() => setSection("transcription")}
                      >
                        <span className={`${s.iconBadge} ${s.iconRed}`} aria-hidden="true">
                          <Mic size={16} />
                        </span>
                        <span className={s.menuLabel}>Transcription</span>
                        <span className={s.menuValue}>
                          {stats && total > 0
                            ? `${stats.done}/${total}`
                            : autoTranscribe
                              ? "Auto"
                              : "Off"}
                        </span>
                        <ChevronRight size={18} className={s.menuChevron} />
                      </button>

                      <button
                        type="button"
                        className={s.menuRow}
                        onClick={() => setSection("ai")}
                      >
                        <span className={`${s.iconBadge} ${s.iconPurple}`} aria-hidden="true">
                          <Sparkles size={16} />
                        </span>
                        <span className={s.menuLabel}>Archive AI</span>
                        <span className={s.menuValue}>
                          {llmUrl || llmEnv ? "Connected" : "Search only"}
                        </span>
                        <ChevronRight size={18} className={s.menuChevron} />
                      </button>

                      <button
                        type="button"
                        className={s.menuRow}
                        onClick={() => setSection("translation")}
                      >
                        <span className={`${s.iconBadge} ${s.iconBlue}`} aria-hidden="true">
                          <Languages size={16} />
                        </span>
                        <span className={s.menuLabel}>Translation</span>
                        <span className={s.menuValue}>MyMemory</span>
                        <ChevronRight size={18} className={s.menuChevron} />
                      </button>

                      <button
                        type="button"
                        className={s.menuRow}
                        onClick={() => setSection("security")}
                      >
                        <span className={`${s.iconBadge} ${s.iconGray}`} aria-hidden="true">
                          <LockKeyhole size={16} />
                        </span>
                        <span className={s.menuLabel}>Access Security</span>
                        <span className={s.menuValue}>
                          {basicAuthEnabled || basicAuthEnvLocked ? "On" : "Off"}
                        </span>
                        <ChevronRight size={18} className={s.menuChevron} />
                      </button>
                    </div>
                  )}

                  {/* 1. Transcription */}
                  {section === "transcription" && (
                  <section className={s.section} aria-labelledby="sec-whisper">
                    <div className={s.sectionHead}>
                      <h2 id="sec-whisper" className={s.sectionTitle}>
                        <span className={`${s.iconBadge} ${s.iconRed}`} aria-hidden="true">
                          <Mic size={16} />
                        </span>
                        Transcription
                      </h2>
                    </div>

                    <div className={s.field}>
                      <label htmlFor="whisper-url" className={s.fieldLabel}>
                        Whisper API URL
                      </label>
                      <div className={s.inputRow}>
                        <input
                          id="whisper-url"
                          name="whisperUrl"
                          type="url"
                          className={`input ${s.input}`}
                          placeholder={whisperEnv || "http://whisper:8080/inference"}
                          value={whisperUrl}
                          onChange={(e) => {
                            setWhisperUrl(e.target.value);
                            setWhisperProbe(null);
                            setSaveMsg("");
                            setSaveError("");
                          }}
                          aria-describedby="whisper-url-hint"
                          spellCheck={false}
                          autoComplete="off"
                        />
                        <button
                          type="button"
                          className={s.secondary}
                          disabled={whisperProbing}
                          onClick={() => void testConnection("whisper")}
                        >
                          {whisperProbing ? "Testing…" : "Test"}
                        </button>
                      </div>
                      <p id="whisper-url-hint" className={s.hint}>
                        Leave empty to use default
                        {whisperEnv ? ` (${whisperEnv})` : " (disabled)"}.
                      </p>
                      {whisperProbe && (
                        <p
                          role="status"
                          className={whisperProbe.ok ? s.okText : s.errText}
                        >
                          {whisperProbe.ok ? (
                            <Check size={15} />
                          ) : (
                            <AlertTriangle size={15} />
                          )}
                          {whisperProbe.message}
                        </p>
                      )}
                    </div>

                    <label className={s.switchRow}>
                      <span id="auto-tr-label">
                        Auto-transcribe new voice &amp; video messages
                      </span>
                      <input
                        type="checkbox"
                        className={s.checkbox}
                        checked={autoTranscribe}
                        aria-labelledby="auto-tr-label"
                        aria-describedby="auto-tr-hint"
                        onChange={(e) => {
                          setAutoTranscribe(e.target.checked);
                          setSaveMsg("");
                          setSaveError("");
                        }}
                      />
                    </label>
                    <p id="auto-tr-hint" className={s.hint}>
                      Automatically queues newly imported voice notes and video messages.
                      Existing backlog can be queued below.
                    </p>

                    {stats && (
                      <div className={s.progressWrap}>
                        <div className={s.progressHead}>
                          <span className={s.progressTitle} aria-live="polite">
                            {stats.queued > 0
                              ? "Transcribing…"
                              : total > 0 && stats.done === total
                                ? "All transcribed"
                                : "Transcription progress"}
                          </span>
                          <span className={s.progressNums}>
                            {stats.done} / {total} ({donePct}%)
                          </span>
                        </div>

                        <div
                          className={s.progressTrack}
                          role="progressbar"
                          aria-label="Transcription progress"
                          aria-valuemin={0}
                          aria-valuemax={total || 100}
                          aria-valuenow={stats.done}
                        >
                          {stats.done > 0 && (
                            <div
                              className={s.segDone}
                              style={{ width: pct(stats.done) }}
                            />
                          )}
                          {stats.queued > 0 && (
                            <div
                              className={s.segQueued}
                              style={{ width: pct(stats.queued) }}
                            />
                          )}
                          {stats.failed > 0 && (
                            <div
                              className={s.segFailed}
                              style={{ width: pct(stats.failed) }}
                            />
                          )}
                        </div>

                        <div className={s.legend}>
                          {[
                            { label: "Done", count: stats.done, cls: s.dotDone },
                            { label: "Queued", count: stats.queued, cls: s.dotQueued },
                            { label: "Failed", count: stats.failed, cls: s.dotFailed },
                            { label: "Pending", count: stats.pending, cls: s.dotPending },
                          ].map((item) => (
                            <span
                              key={item.label}
                              className={`${s.legendItem} ${item.count === 0 ? s.legendItemZero : ""}`}
                            >
                              <span
                                className={`${s.dot} ${item.cls}`}
                                aria-hidden="true"
                              />
                              {item.label} <strong>{item.count}</strong>
                            </span>
                          ))}
                        </div>

                        {pollError && (
                          <p role="status" className={s.warnText}>
                            <AlertTriangle size={15} />
                            Live updates paused — retrying…
                            <button
                              type="button"
                              className={s.secondary}
                              onClick={() => void refreshStats()}
                            >
                              <RefreshCw size={14} />
                              Refresh
                            </button>
                          </p>
                        )}
                      </div>
                    )}

                    {confirmQueue && stats && (
                      <div className={s.confirmBox} role="alert">
                        <span>
                          Queue {stats.pending} voice/video messages for Whisper?
                        </span>
                        <div className={s.actionRow}>
                          <button
                            type="button"
                            className={s.secondary}
                            onClick={() => void runEnqueueAll()}
                          >
                            Start
                          </button>
                          <button
                            type="button"
                            className={s.secondary}
                            onClick={() => setConfirmQueue(false)}
                          >
                            Cancel
                          </button>
                        </div>
                      </div>
                    )}

                    <div className={s.actionRow}>
                      <button
                        type="button"
                        className={s.secondary}
                        disabled={queueBusy || !stats || stats.pending === 0}
                        onClick={() => {
                          if (stats && stats.pending > 10) {
                            setConfirmQueue(true);
                          } else {
                            void runEnqueueAll();
                          }
                        }}
                      >
                        <RefreshCw
                          size={15}
                          className={queueBusy ? s.spinning : undefined}
                        />
                        {queueBusy
                          ? "Queueing…"
                          : stats && stats.pending > 0
                            ? `Transcribe ${stats.pending} pending`
                            : "No pending messages"}
                      </button>

                      {stats && stats.failed > 0 && (
                        <button
                          type="button"
                          className={s.secondary}
                          disabled={queueBusy}
                          onClick={() => void runRetryFailed()}
                        >
                          <RotateCcw size={15} />
                          Retry failed ({stats.failed})
                        </button>
                      )}
                    </div>

                    {queueMsg && (
                      <p role="status" className={s.okText}>
                        <Check size={15} />
                        {queueMsg}
                      </p>
                    )}
                    {queueError && (
                      <p role="alert" className={s.errText}>
                        <AlertTriangle size={15} />
                        {queueError}
                      </p>
                    )}
                  </section>
                  )}

                  {/* 2. Archive AI */}
                  {section === "ai" && (
                  <section className={s.section} aria-labelledby="sec-ai">
                    <div className={s.sectionHead}>
                      <h2 id="sec-ai" className={s.sectionTitle}>
                        <span className={`${s.iconBadge} ${s.iconPurple}`} aria-hidden="true">
                          <Sparkles size={16} />
                        </span>
                        Archive AI (@archive_ai_bot)
                      </h2>
                    </div>

                    <div id="ai-panel" className={s.form}>
                        <div className={s.field}>
                          <label htmlFor="llm-url" className={s.fieldLabel}>
                            LLM API URL (OpenAI-compatible / Ollama)
                          </label>
                          <div className={s.inputRow}>
                            <input
                              id="llm-url"
                              name="llmUrl"
                              type="url"
                              className={`input ${s.input}`}
                              placeholder={
                                llmEnv || "http://host.docker.internal:11434/v1"
                              }
                              value={llmUrl}
                              onChange={(e) => {
                                setLlmUrl(e.target.value);
                                setLlmProbe(null);
                                setSaveMsg("");
                                setSaveError("");
                              }}
                              aria-describedby="llm-hint"
                              spellCheck={false}
                              autoComplete="off"
                            />
                            <button
                              type="button"
                              className={s.secondary}
                              disabled={llmProbing}
                              onClick={() => void testConnection("llm")}
                            >
                              {llmProbing ? "Testing…" : "Test"}
                            </button>
                          </div>
                          {llmProbe && (
                            <p
                              role="status"
                              className={llmProbe.ok ? s.okText : s.errText}
                            >
                              {llmProbe.ok ? (
                                <Check size={15} />
                              ) : (
                                <AlertTriangle size={15} />
                              )}
                              {llmProbe.message}
                            </p>
                          )}
                        </div>

                        <div className={s.field} style={{ marginTop: 10 }}>
                          <label htmlFor="llm-model" className={s.fieldLabel}>
                            Model
                          </label>
                          <input
                            id="llm-model"
                            name="llmModel"
                            type="text"
                            className={`input ${s.input}`}
                            placeholder="llama3.2 / qwen2.5 / gpt-4o-mini"
                            value={llmModel}
                            onChange={(e) => {
                              setLlmModel(e.target.value);
                              setSaveMsg("");
                              setSaveError("");
                            }}
                            spellCheck={false}
                            autoComplete="off"
                          />
                        </div>

                        <div className={s.field} style={{ marginTop: 10 }}>
                          <label htmlFor="llm-key" className={s.fieldLabel}>
                            API Key (optional)
                          </label>
                          <div className={s.inputRow}>
                            <div className={s.inputWrap}>
                              <input
                                id="llm-key"
                                name="llmApiKey"
                                type={showLlmKey ? "text" : "password"}
                                className={`input ${s.input} ${s.inputWithToggle}`}
                                placeholder={
                                  keyDirty && llmApiKey === ""
                                    ? "Will be removed on save"
                                    : hasLlmApiKey
                                      ? "Saved (enter to replace)"
                                      : "sk-…"
                                }
                                value={llmApiKey}
                                onChange={(e) => {
                                  setLlmApiKey(e.target.value);
                                  setKeyDirty(true);
                                  setSaveMsg("");
                                  setSaveError("");
                                }}
                                autoComplete="new-password"
                              />
                              <button
                                type="button"
                                className={s.inputToggle}
                                aria-label={showLlmKey ? "Hide API key" : "Show API key"}
                                onClick={() => setShowLlmKey((v) => !v)}
                              >
                                {showLlmKey ? <EyeOff size={18} /> : <Eye size={18} />}
                              </button>
                            </div>
                            {hasLlmApiKey && !(keyDirty && llmApiKey === "") && (
                              <button
                                type="button"
                                className={s.dangerBtn}
                                onClick={() => {
                                  setLlmApiKey("");
                                  setKeyDirty(true);
                                  setSaveMsg("");
                                }}
                              >
                                <Trash2 size={15} />
                                Remove
                              </button>
                            )}
                          </div>
                        </div>

                        <p id="llm-hint" className={s.hint}>
                          Optional. Without an external model, @archive_ai_bot still
                          performs instant keyword and transcript search.
                        </p>
                      </div>
                  </section>
                  )}

                  {/* 3. Translation */}
                  {section === "translation" && (
                  <section className={s.section} aria-labelledby="sec-translation">
                    <h2 id="sec-translation" className={s.sectionTitle}>
                      <span className={`${s.iconBadge} ${s.iconBlue}`} aria-hidden="true">
                        <Languages size={16} />
                      </span>
                      Translation
                    </h2>
                    <div className={s.providerRow}>
                      <div>
                        <div className={s.providerName}>MyMemory</div>
                        <div className={s.providerSub}>
                          api.mymemory.translated.net
                        </div>
                      </div>
                      <span className={s.badge}>Active</span>
                    </div>
                    <p className={s.hint}>
                      Used for in-app message translation.
                    </p>
                  </section>
                  )}

                  {/* 4. Access Security */}
                  {section === "security" && (
                  <section className={s.section} aria-labelledby="sec-auth">
                    <div className={s.sectionHead}>
                      <h2 id="sec-auth" className={s.sectionTitle}>
                        <span className={`${s.iconBadge} ${s.iconGray}`} aria-hidden="true">
                          <LockKeyhole size={16} />
                        </span>
                        Access Security
                      </h2>
                      {basicAuthEnvLocked && (
                        <span className={s.lockBadge}>
                          <LockKeyhole size={13} /> Managed by env
                        </span>
                      )}
                    </div>

                    <label
                      className={`${s.switchRow} ${basicAuthEnvLocked ? s.switchRowDisabled : ""}`}
                    >
                      <span id="basic-auth-label">Enable HTTP Basic Auth</span>
                      <input
                        type="checkbox"
                        className={s.checkbox}
                        checked={basicAuthEnabled}
                        disabled={basicAuthEnvLocked}
                        aria-labelledby="basic-auth-label"
                        aria-describedby="basic-auth-hint"
                        onChange={(e) => {
                          setBasicAuthEnabled(e.target.checked);
                          setSaveMsg("");
                          setSaveError("");
                        }}
                      />
                    </label>

                    {(basicAuthEnabled || basicAuthEnvLocked) && (
                      <>
                        <div className={s.field}>
                          <label htmlFor="basic-user" className={s.fieldLabel}>
                            Username
                          </label>
                          <input
                            id="basic-user"
                            name="basicAuthUser"
                            type="text"
                            className={`input ${s.input}`}
                            placeholder="admin"
                            value={basicAuthUser}
                            disabled={basicAuthEnvLocked}
                            onChange={(e) => {
                              setBasicAuthUser(e.target.value);
                              setSaveMsg("");
                              setSaveError("");
                            }}
                            autoComplete="username"
                            spellCheck={false}
                          />
                        </div>

                        <div className={s.field}>
                          <label htmlFor="basic-pass" className={s.fieldLabel}>
                            Password
                          </label>
                          <div className={s.inputRow}>
                            <div className={s.inputWrap}>
                              <input
                                id="basic-pass"
                                name="basicAuthPass"
                                type={showBasicPass ? "text" : "password"}
                                className={`input ${s.input} ${s.inputWithToggle}`}
                                placeholder={
                                  passDirty && basicAuthPass === ""
                                    ? "Will be cleared on save"
                                    : hasBasicAuthPass
                                      ? "Saved (enter to replace)"
                                      : "At least 8 characters"
                                }
                                value={basicAuthPass}
                                disabled={basicAuthEnvLocked}
                                onChange={(e) => {
                                  setBasicAuthPass(e.target.value);
                                  setPassDirty(true);
                                  setSaveMsg("");
                                  setSaveError("");
                                }}
                                autoComplete="new-password"
                              />
                              <button
                                type="button"
                                className={s.inputToggle}
                                disabled={basicAuthEnvLocked}
                                aria-label={
                                  showBasicPass ? "Hide password" : "Show password"
                                }
                                onClick={() => setShowBasicPass((v) => !v)}
                              >
                                {showBasicPass ? <EyeOff size={18} /> : <Eye size={18} />}
                              </button>
                            </div>
                            {hasBasicAuthPass &&
                              !basicAuthEnvLocked &&
                              !(passDirty && basicAuthPass === "") && (
                                <button
                                  type="button"
                                  className={s.dangerBtn}
                                  onClick={() => {
                                    setBasicAuthPass("");
                                    setPassDirty(true);
                                    setSaveMsg("");
                                  }}
                                >
                                  <Trash2 size={15} />
                                  Remove
                                </button>
                              )}
                          </div>
                        </div>
                      </>
                    )}

                    {authWillChange && (
                      <p role="status" className={s.warnText}>
                        <AlertTriangle size={15} />
                        Saving will update HTTP Basic Auth and sign out existing
                        sessions.
                      </p>
                    )}

                    <p id="basic-auth-hint" className={s.hint}>
                      {basicAuthEnvLocked
                        ? "Managed via BASIC_AUTH_USER / BASIC_AUTH_PASS environment variables."
                        : "Disabled by default. Passwords are stored securely hashed (Argon2id). Use HTTPS when exposing outside localhost."}
                    </p>
                  </section>
                  )}

                  {saveError && (
                    <p role="alert" className={s.errText}>
                      <AlertTriangle size={16} />
                      {saveError}
                    </p>
                  )}
                  {saveMsg && !isDirty && (
                    <p role="status" className={s.okText}>
                      <Check size={16} />
                      {saveMsg}
                    </p>
                  )}
                </form>
              )}
            </div>

            {!loading && !loadError && isDirty && (
              <div className={s.stickyBar}>
                <button
                  type="button"
                  className={s.secondary}
                  disabled={busy}
                  onClick={discardChanges}
                >
                  Discard
                </button>
                <button
                  type="button"
                  className={`primary ${s.savePrimary}`}
                  disabled={busy}
                  aria-busy={busy}
                  onClick={() => void save()}
                >
                  <Save size={18} />
                  {busy ? "Saving…" : "Save settings"}
                </button>
              </div>
            )}
          </div>
        </div>
      </div>
    </>
  );
}
