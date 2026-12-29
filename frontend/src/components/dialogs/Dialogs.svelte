<script lang="ts">
  import { app, type Dialog } from "../../lib/app.svelte";
  import { plain } from "../../lib/markdown";
  import { backend, call } from "../../lib/services";
  import AddDevice from "./AddDevice.svelte";
  import AddServer from "./AddServer.svelte";
  import Confirm from "./Confirm.svelte";
  import DeleteRole from "./DeleteRole.svelte";
  import EditChannel from "./EditChannel.svelte";
  import EditPlan from "./EditPlan.svelte";
  import EditRole from "./EditRole.svelte";
  import EditServer from "./EditServer.svelte";
  import Invite from "./Invite.svelte";
  import MoveServer from "./MoveServer.svelte";
  import RemoveDevice from "./RemoveDevice.svelte";
  import RemoveMember from "./RemoveMember.svelte";
  import Roles from "./Roles.svelte";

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
    <!-- svelte-ignore state_referenced_locally -->
    {const opened = dialog}
    {const next = (to: Dialog | null) => app.dialog === opened && (app.dialog = to)}
    {const onclose = () => next(null)}
    {const toRoles = () => next({ kind: "roles", server: server?.id ?? "" })}
    {#if dialog.kind === "add-server"}
      <AddServer tab={dialog.tab} {onclose} />
    {:else if dialog.kind === "invite"}
      <Invite server={dialog.server} {onclose} />
    {:else if dialog.kind === "edit-server" && server}
      <EditServer {server} {onclose} />
    {:else if dialog.kind === "move-server" && server}
      <MoveServer {server} {onclose} />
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
    {:else if dialog.kind === "channel" && server}
      <EditChannel {server} channel={dialog.channel} {onclose} />
    {:else if dialog.kind === "delete-channel"}
      <Confirm
        title="Delete {dialog.channel.name}?"
        confirm="Delete channel"
        onconfirm={() => backend.deleteChannel(dialog.server, dialog.channel.id)}
        {onclose}
      >
        It disappears for everyone, along with its messages.
      </Confirm>
    {:else if dialog.kind === "roles" && server}
      <Roles {server} {onclose} />
    {:else if dialog.kind === "role" && server}
      <EditRole {server} role={dialog.role} onclose={toRoles} />
    {:else if dialog.kind === "delete-role" && server}
      <DeleteRole {server} role={dialog.role} onclose={toRoles} />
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
    {:else if dialog.kind === "plan" && server}
      <EditPlan {server} plan={dialog.plan} {onclose} />
    {:else if dialog.kind === "delete-plan"}
      <Confirm
        title="Delete {dialog.plan.name}?"
        confirm="Delete plan"
        onconfirm={() => backend.remove(dialog.server, dialog.plan.id)}
        {onclose}
      >
        It disappears for everyone.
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
            You created this server. Nobody else can give roles or remove people after you leave.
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
