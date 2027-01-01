import { Events as Wails, Window } from "@wailsio/runtime";
import * as App from "../../bindings/github.com/piheta/sept/internal/app/app";
import * as Desktop from "../../bindings/github.com/piheta/sept/internal/desktop/desktop";
import * as Updates from "../../bindings/github.com/piheta/sept/internal/update/updates";
import { kindOf } from "./files";
import type { Backend, Events, InviteCard, Message, OwnWindow, State, UpdateStatus } from "./types";

// The generated types allow null for every list, because Go does. Our Go code
// always sends empty lists instead, hence the casts.
const messages = (found: Promise<unknown>) => found as Promise<Message[]>;

/** As in Go. */
const PIECE = 1000 << 10;
/** Pieces of a file that are on their way at the same time. */
const AT_ONCE = 3;

export const base64 = (data: Blob) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve((reader.result as string).split(",")[1]);
    reader.onerror = () => reject(new Error("the file can't be read any more"));
    reader.readAsDataURL(data);
  });

const upload: Backend["upload"] = async (server, file, { width, height }, onprogress, signal) => {
  const id = await App.NewFile(server, file.name, file.type, file.size, width, height);
  let next = 0;
  let done = 0;
  const work = async () => {
    while (next * PIECE < file.size) {
      signal.throwIfAborted();
      const n = next++;
      const piece = file.slice(n * PIECE, (n + 1) * PIECE);
      await App.AddPiece(id, n, await base64(piece));
      onprogress((done += piece.size));
    }
  };
  const stop = () => void App.DropFile(id);
  signal.addEventListener("abort", stop, { once: true });
  try {
    await Promise.all(Array.from({ length: AT_ONCE }, work));
    signal.throwIfAborted();
    return id;
  } catch (err) {
    stop();
    throw err;
  } finally {
    signal.removeEventListener("abort", stop);
  }
};

/** Passes a picture on. A GIF goes to this device first, which keeps it or not. */
async function setPicture(
  use: (still: string, gif: string) => Promise<void>,
  picture: Blob | null,
  gif?: File,
) {
  const still = picture ? await base64(picture) : "";
  if (!gif) return use(still, "");
  const none = { width: 0, height: 0 };
  const id = await upload("", gif, none, () => {}, new AbortController().signal);
  try {
    await use(still, id);
  } catch (err) {
    void App.DropFile(id);
    throw err;
  }
}

async function blobUrl(url: string, type: string) {
  const response = await fetch(url);
  if (!response.ok) throw new Error("the file can't be read");
  return URL.createObjectURL(new Blob([await response.arrayBuffer()], { type }));
}

const fetchFile: Backend["fetchFile"] = async (server, message, index, file, wanted) => {
  const pixels = await App.FetchFile(server, message, index, wanted);
  const url = `/files/${server}/${file.id}?type=${encodeURIComponent(file.type)}`;
  if (kindOf(file) === "image") return { url, pixels };
  // Not every web view can play media straight from the app's own address.
  // QuickTime files are close enough to MP4 for Chromium, if it isn't told.
  const type = file.type === "video/quicktime" ? "video/mp4" : file.type;
  return { url: await blobUrl(url, type), pixels };
};

export const backend: Backend = {
  getState: () => App.GetState() as Promise<State>,
  setName: App.SetName,
  newWords: App.NewWords,
  setUp: App.SetUp,
  setAbout: App.SetAbout,
  setPicture: (part, ...rest) => setPicture((...ids) => App.SetPicture(part, ...ids), ...rest),
  // That of an invite is an address already.
  pictureUrl: (id) => (id.startsWith("data:") ? id : `/pictures/${id}`),
  // As a blob, all places that show it share one copy.
  fetchGif: async (id) => blobUrl(await App.FetchGIF(id), "image/gif"),

  offerLink: App.OfferLink,
  linkTo: App.LinkTo,
  acceptLink: App.AcceptLink,
  cancelLink: App.CancelLink,
  removeDevices: App.RemoveDevices,
  erase: App.Erase,

  addNode: App.AddNode,
  removeNode: App.RemoveNode,
  preferNode: App.PreferNode,
  onlyOwnNodes: App.OnlyOwnNodes,

  createServer: App.CreateServer,
  joinServer: App.JoinServer,
  moveServer: App.MoveServer,
  newKey: App.NewKey,
  leaveServer: App.LeaveServer,
  editServer: App.EditServer,
  setServerPicture: (server, part, ...rest) =>
    setPicture((...ids) => App.SetServerPicture(server, part, ...ids), ...rest),
  arrangeChannels: App.ArrangeChannels,
  saveRole: App.SaveRole,
  deleteRole: App.DeleteRole,
  giveRole: App.GiveRole,
  arrangeRoles: App.ArrangeRoles,
  invite: App.Invite,
  readInvite: (...args) => App.ReadInvite(...args) as Promise<InviteCard>,

  openChat: App.OpenChat,
  acceptChat: App.AcceptChat,
  declineChat: App.DeclineChat,

  saveChannel: App.SaveChannel,
  deleteChannel: App.DeleteChannel,

  messages: (...args) => messages(App.Messages(...args)),
  send: App.Send,
  upload,
  dropUpload: (id) => void App.DropFile(id),
  fetchFile,
  saveFile: App.SaveFile,
  edit: App.Edit,
  remove: App.Remove,
  react: App.React,
  pin: App.Pin,
  savePlan: App.SavePlan,
  markRead: App.MarkRead,
  typing: App.Typing,
  lookAt: App.LookAt,
  search: (...args) => messages(App.Search(...args)),

  desktopStatus: Desktop.Status,
  allowNotifications: Desktop.Allow,
  notify: Desktop.Notify,
  setUnread: Desktop.SetUnread,
  keepRunning: Desktop.KeepRunning,
  startAtLogin: Desktop.StartAtLogin,
  showButtons: Desktop.ShowButtons,
  keepOnTop: Desktop.KeepOnTop,
  movePopout: Desktop.MovePopout,
  shapePopouts: Desktop.ShapePopouts,
  roundCorners: Desktop.RoundCorners,

  openChatWindow: Desktop.OpenChat,
  chatWindows: () => Desktop.Chats() as Promise<OwnWindow[]>,
  closeChatWindow: Desktop.CloseChat,
  chatInFront: Desktop.ChatInFront,
  holdChat: Desktop.HoldChat,
  nameWindow: (title) => Window.SetTitle(title),
  openInMain: Desktop.OpenInMain,
  pressInMain: Desktop.PressInMain,

  pageShown: () => Updates.Shown() as Promise<UpdateStatus>,
  checkUpdate: Updates.Check,
  restartUpdate: Updates.Restart,

  on: (event, handler) => Wails.On(event, ({ data }) => handler(data as Events[typeof event])),
};
