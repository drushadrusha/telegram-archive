import React, { useState, useRef, useEffect } from "react";
import {
  Archive,
  Check,
  Pencil,
  Plus,
  X,
  Ellipsis,
  Trash2,
} from "lucide-react";
import { api, profile, bytes, warn, type Msg } from "./api";
import "./controls.css";

export function Modal({
  title,
  close,
  children,
}: {
  title: string;
  close: () => void;
  children: React.ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current!;
    el.showModal();
    return () => el.close();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-label={title}
      className="sheet"
      onCancel={close}
      onClick={(e) => {
        if (e.target === ref.current) close();
      }}
    >
      <header>
        <b>{title}</b>
        <button aria-label="Close" onClick={close}>
          <X />
        </button>
      </header>
      <div className="sheetBody">{children}</div>
    </dialog>
  );
}
type Account = { id: string; label: string; display: string; owner?: string };
function switchTo(id: string, fresh = false) {
  sessionStorage.setItem("profile", id);
  if (fresh) sessionStorage.setItem("connect", id);
  location.reload();
}
const label = (a: Account) =>
  a.label || a.display || (a.id === "main" ? "Main account" : "New account");
export function Accounts() {
  const [opened, open] = useState(false),
    [accounts, set] = useState<Account[]>([]),
    [edit, select] = useState<Account | null>(),
    [busy, wait] = useState(false),
    [error, fail] = useState("");
  function load() {
    api<Account[]>("accounts")
      .then(set)
      .catch((e) => fail(e.message));
  }
  useEffect(() => {
    load();
  }, []);
  const active = accounts.find((a) => a.id === profile);
  function close() {
    open(false);
    select(undefined);
    fail("");
  }
  return (
    <>
      <button
        className="switch"
        title="Switch account"
        onClick={() => {
          open(true);
          load();
        }}
      >
        <span className="brand">
          <Archive />
        </span>
        <b>
          {active && (accounts.length > 1 || active.label)
            ? label(active)
            : "Local Archive"}
        </b>
        <span>⌄</span>
      </button>
      {opened && (
        <Modal
          title={
            edit === undefined
              ? "Accounts"
              : edit
                ? "Rename account"
                : "Add Telegram account"
          }
          close={close}
        >
          {edit === undefined ? (
            <>
              {accounts.map((a) => (
                <div className="accountLine" key={a.id}>
                  <button
                    onClick={() =>
                      a.id === profile ? close() : switchTo(a.id)
                    }
                  >
                    {a.id === profile && <Check size={18} />}
                    <span>
                      {label(a)}
                      <small>
                        {a.owner ? "Telegram ID " + a.owner : "Not connected"}
                      </small>
                    </span>
                  </button>
                  <button title="Rename account" onClick={() => select(a)}>
                    <Pencil size={17} />
                  </button>
                </div>
              ))}
              <button onClick={() => select(null)}>
                <Plus size={19} />
                Add account
              </button>
            </>
          ) : (
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                wait(true);
                try {
                  const value = new FormData(e.currentTarget).get("name");
                  const result = await api<{ id: string }>("accounts", {
                    account: edit?.id,
                    value,
                  });
                  if (edit) {
                    load();
                    close();
                  } else switchTo(result.id, true);
                } catch (e) {
                  fail(String(e));
                } finally {
                  wait(false);
                }
              }}
            >
              <label>
                Local account name
                <input
                  maxLength={80}
                  name="name"
                  defaultValue={edit?.label}
                  placeholder={edit ? label(edit) : "Personal, Work…"}
                />
              </label>
              <p>
                {edit
                  ? "Leave blank to restore the default name. Telegram is unchanged."
                  : "This account has its own chats, files and Telegram session. All accounts use the same archive password."}
              </p>
              <button disabled={busy} className="primary">
                {edit ? "Save" : "Continue to Telegram"}
              </button>
            </form>
          )}
          {error && <p className="error">{error}</p>}
        </Modal>
      )}
    </>
  );
}
export function Alias({
  id,
  name,
  alias,
}: {
  id: string;
  name: string;
  alias?: string;
}) {
  const [value, set] = useState(alias || name);
  const save = (value: string) =>
    api("archive/alias", { account: id, value })
      .then(() => window.dispatchEvent(new Event("archiveChanged")))
      .catch(warn);
  return (
    <form
      className="aliasForm"
      onSubmit={(e) => {
        e.preventDefault();
        void save(value);
      }}
    >
      <label>
        Local name
        <input
          maxLength={80}
          value={value}
          onChange={(e) => set(e.target.value)}
        />
      </label>
      <small>Only in this archive. Telegram stays unchanged.</small>
      <button disabled={!value.trim() || value.trim() === name}>
        Save name
      </button>
      {alias && (
        <button type="button" onClick={() => save("")}>
          Reset name
        </button>
      )}
    </form>
  );
}
export function Actions({
  m,
  open,
  show,
}: {
  m: Msg;
  open: boolean;
  show: (id: number) => void;
}) {
  const [target, pick] = useState({ id: m.ID, key: "" }),
    [error, fail] = useState(""),
    [busy, wait] = useState(false);
  function close() {
    pick({ id: m.ID, key: "" });
    show(0);
    fail("");
  }
  const id = target.id;
  return (
    <>
      <button
        className={"messageMenu " + (m.Out ? "mine" : "")}
        title="Message actions"
        onClick={() => show(m.ID)}
      >
        <Ellipsis size={17} />
      </button>
      {open && (
        <Modal title="Delete from archive" close={close}>
          <p>
            This permanently removes the selected content from this local
            archive. Future scans will skip it. Telegram stays unchanged.
          </p>
          {m.parts?.map((part) => (
            <div key={part.ID} className="deleteOptions">
              {m.parts!.length > 1 && <small>Album item #{part.ID}</small>}
              <label>
                <input
                  type="radio"
                  name="target"
                  checked={part.ID === id && !target.key}
                  onChange={() => pick({ id: part.ID, key: "" })}
                />
                Message and its attachments
              </label>
              {part.Assets?.map((a) => (
                <label key={a.Key}>
                  <input
                    type="radio"
                    name="target"
                    checked={part.ID === id && target.key === a.Key}
                    onChange={() => pick({ id: part.ID, key: a.Key })}
                  />
                  Only {a.Name || a.Kind} · {bytes(a.Size)}
                </label>
              ))}
            </div>
          ))}
          {error && <p className="error">{error}</p>}
          <div className="line">
            <button onClick={close}>Cancel</button>
            <button
              className="danger"
              disabled={busy}
              onClick={async () => {
                wait(true);
                try {
                  await api("archive/delete", {
                    chat: m.Chat,
                    id,
                    key: target.key,
                  });
                  close();
                  window.dispatchEvent(new Event("archiveChanged"));
                } catch (e) {
                  fail(String(e));
                } finally {
                  wait(false);
                }
              }}
            >
              <Trash2 size={17} />
              {target.key ? "Remove media" : "Delete message"}
            </button>
          </div>
        </Modal>
      )}
    </>
  );
}
