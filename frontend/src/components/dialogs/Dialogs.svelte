<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { plain } from "../../lib/markdown";
  import { backend, call } from "../../lib/services";
  import AddDevice from "./AddDevice.svelte";
  import AddServer from "./AddServer.svelte";
  import Confirm from "./Confirm.svelte";
  import Invite from "./Invite.svelte";
  import Members from "./Members.svelte";
  import MoveServer from "./MoveServer.svelte";
  import NameDialog from "./NameDialog.svelte";
  import RemoveDevice from "./RemoveDevice.svelte";
  import RemoveMember from "./RemoveMember.svelte";

  const dialog = $derived(app.dialog);
  const server = $derived(
    dialog && "server" in dialog ? app.servers.find((s) => s.id === dialog.server) : undefined,
  );
  /** Whether we have others than this one. */
  const several = $derived(!!app.me?.devices.some((d) => d.key !== app.me?.device));
</script>

{#if dialog}
  {#key dialog}
    <!-- A dialog that opened another one must not close its successor. -->
    {const onclose = () => app.dialog === dialog && (app.dialog = null)}
    {#if dialog.kind === "add-server"}
      <AddServer tab={dialog.tab} {onclose} />
    {:else if dialog.kind === "invite"}
      <Invite server={dialog.server} {onclose} />
    {:else if dialog.kind === "rename-server"}
      <NameDialog
        title="Rename server"
        confirm="Rename"
        initial={server?.name}
        onsave={(name) => backend.renameServer(dialog.server, name)}
        {onclose}
      />
    {:else if dialog.kind === "move-server" && server}
      <MoveServer {server} {onclose} />
    {:else if dialog.kind === "members" && server}
      <Members {server} {onclose} />
    {:else if dialog.kind === "remove-member" && server}
      <RemoveMember {server} person={dialog.person} {onclose} />
    {:else if dialog.kind === "reset-invites" && server}
      <Confirm
        title="Reset invites for {server.name}?"
        confirm="Reset"
        look="main"
        onconfirm={async () => {
          const removed = server.removed.map((m) => m.key);
          await backend.newKey(server.id, removed);
          app.toast("info", "Invites reset", "Old ones don't work any more.");
        }}
        {onclose}
      >
        All invites so far stop working, whoever made them. Everyone here stays.
      </Confirm>
    {:else if dialog.kind === "channel"}
      <NameDialog
        title={dialog.id ? "Rename channel" : "New channel"}
        confirm={dialog.id ? "Rename" : "Create"}
        initial={dialog.name}
        kind={dialog.id ? undefined : dialog.channelKind}
        onsave={async (name, kind) => {
          const id = await backend.saveChannel(
            dialog.server,
            dialog.id,
            name,
            dialog.id ? dialog.channelKind : kind,
          );
          if (!dialog.id && kind === "text") app.open(dialog.server, id);
        }}
        {onclose}
      />
    {:else if dialog.kind === "delete-channel"}
      <Confirm
        title="Delete {dialog.name}?"
        confirm="Delete channel"
        onconfirm={() => backend.deleteChannel(dialog.server, dialog.id)}
        {onclose}
      >
        It disappears for everyone, along with its messages.
      </Confirm>
    {:else if dialog.kind === "delete-message"}
      <Confirm
        title="Delete this message?"
        confirm="Delete"
        onconfirm={() => backend.remove(dialog.server, dialog.message.id)}
        {onclose}
      >
        <p class="line-clamp-4 rounded-md bg-field p-2.5 break-words">
          {plain(dialog.message.text) || dialog.message.files.map((f) => f.name).join(", ")}
        </p>
        <p class="mt-2 text-[0.84rem] text-gray-400">People who already read it may remember it.</p>
      </Confirm>
    {:else if dialog.kind === "leave-server"}
      <Confirm
        title={server?.out ? `Remove ${server.name}?` : `Leave ${server?.name ?? "this server"}?`}
        confirm={server?.out ? "Remove" : "Leave"}
        onconfirm={async () => {
          if (call.server === dialog.server) await call.leave();
          await backend.leaveServer(dialog.server);
        }}
        {onclose}
      >
        Its messages are removed from {several ? "all your devices" : "this device"}. You need an
        invite to come back.
        {#if server?.owner}
          <p class="mt-2 text-amber-200">
            You created this server. Nobody else can manage it after you leave.
          </p>
        {/if}
      </Confirm>
    {:else if dialog.kind === "add-device"}
      <AddDevice {onclose} />
    {:else if dialog.kind === "remove-device"}
      <RemoveDevice device={dialog.device} {onclose} />
    {:else if dialog.kind === "erase"}
      <Confirm
        title="Delete everything on this device?"
        confirm="Delete everything"
        onconfirm={() => {
          localStorage.clear();
          return backend.erase();
        }}
        {onclose}
      >
        {#if app.me?.removed}
          Your other devices keep what they have.
        {:else if several}
          Your other devices keep what they have. Remove this one there as well.
        {:else}
          <p class="text-amber-200">
            This is your only device. Nobody can bring back your messages or, without your 12 words,
            who you are.
          </p>
        {/if}
      </Confirm>
    {/if}
  {/key}
{/if}
