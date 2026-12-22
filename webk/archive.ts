import { TLSerialization } from "@lib/mtproto/tl_utils";
async function read(path: string, body?: unknown) {
  const res = await fetch(
    "/local/" + path,
    body
      ? {
          method: "POST",
          headers: {
            "Content-Type": "application/octet-stream",
            "X-Archive": "1",
          },
          body: body as Uint8Array,
        }
      : undefined,
  );
  if (!res.ok) throw { code: 403, type: "ARCHIVE_DISCONNECTED" };
  return JSON.parse(await res.text(), (_, v) => {
    if (v && typeof v.$bytes === "string")
      return Uint8Array.from(atob(v.$bytes), (c) => c.charCodeAt(0));
    return v;
  });
}
let owner: number;
function key(p: any) {
  return p.user_id
    ? "u" + p.user_id
    : p.channel_id
      ? "c" + p.channel_id
      : p.chat_id
        ? "g" + p.chat_id
        : "u" + owner;
}
export async function archive(method: string, p: any = {}): Promise<any> {
  if (!owner) owner = +(await read("self")).id;

  const date = Math.floor(Date.now() / 1000);
  const state = {
    _: "updates.state",
    pts: 1,
    qts: 1,
    date,
    seq: 1,
    unread_count: 0,
  };
  const empty = { dialogs: [], users: [], chats: [], messages: [] };
  switch (method) {
    case "account.getContentSettings":
      return { _: "account.contentSettings", pFlags: {} };
    case "messages.getAllDrafts":
      return { _: "updates", updates: [], users: [], chats: [], date, seq: 1 };
    case "messages.getScheduledHistory":
      return { _: "messages.messages", messages: [], users: [], chats: [] };
    case "messages.search":
    case "messages.searchGlobal":
    case "messages.getReplies":
    case "messages.getSearchCounters":
    case "messages.getMessages":
    case "channels.getMessages":
    case "messages.getFullChat":
    case "channels.getFullChannel":
    case "channels.getParticipants":
    case "contacts.search":
    case "users.getFullUser":
    case "messages.getCommonChats":
    case "messages.getPeerSettings": {
      const request = new TLSerialization();
      request.storeMethod(method, p);
      return read("tl/query", request.getBytes(true));
    }
    case "users.getUsers":
      return read(
        "tl/users?ids=" + p.id.map((u: any) => u.user_id || owner).join(","),
      );
    case "messages.getCustomEmojiDocuments":
      return read("tl/emoji?ids=" + p.document_id.join(","));
    case "updates.getState":
      return state;
    case "updates.getDifference":
      return { _: "updates.differenceEmpty", date, seq: 1 };
    case "messages.getDialogFilters":
      return { _: "messages.dialogFilters", filters: [], pFlags: {} };
    case "messages.getPinnedDialogs":
      return { _: "messages.peerDialogs", ...empty, state };
    case "contacts.getContacts":
      return {
        _: "contacts.contacts",
        contacts: [],
        users: [],
        saved_count: 0,
      };
    case "help.getConfig":
      return {
        _: "config",
        pFlags: {},
        date,
        expires: date + 86400,
        this_dc: 2,
        dc_options: [],
        chat_size_max: 200,
        pinned_dialogs_count_max: 5,
      };
    case "help.getAppConfig":
      return {
        _: "help.appConfig",
        hash: 1,
        config: { _: "jsonObject", value: [] },
      };
    case "messages.getDialogs": {
      if (p.folder_id || p.offset_id)
        return { _: "messages.dialogs", ...empty };
      return read("tl/dialogs");
    }
    case "messages.getHistory": {
      return read(
        "tl/page?chat=" +
          key(p.peer) +
          "&before=" +
          (p.offset_id || 0) +
          "&offset=" +
          (p.add_offset || 0) +
          "&limit=" +
          (p.limit || 50),
      );
    }
    case "upload.getFile": {
      const l = p.location;
      const file =
        l._ === "inputPeerPhotoFileLocation"
          ? "avatar" + l.photo_id
          : l._ === "inputPhotoFileLocation"
            ? "p" + l.id + "_" + l.thumb_size
            : "d" + l.id;
      const res = await fetch("/local/media/" + encodeURIComponent(file), {
        headers: {
          Range: "bytes=" + p.offset + "-" + (+p.offset + p.limit - 1),
        },
      });
      if (!res.ok) throw { code: 400, type: "FILE_INVALID" };
      return {
        _: "upload.file",
        type: { _: "storage.fileUnknown" },
        mtime: 0,
        bytes: new Uint8Array(await res.arrayBuffer()),
      };
    }
    default:
      throw { code: 403, type: "ARCHIVE_READ_ONLY" };
  }
}
