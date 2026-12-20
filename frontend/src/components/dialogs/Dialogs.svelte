<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { plain } from "../../lib/markdown";
  import { backend, call } from "../../lib/services";
  import AddServer from "./AddServer.svelte";
  import Confirm from "./Confirm.svelte";
  import Invite from "./Invite.svelte";
  import MoveServer from "./MoveServer.svelte";
  import NameDialog from "./NameDialog.svelte";

  const dialog = $derived(app.dialog);
  const server = $derived(
    dialog && "server" in dialog ? app.servers.find((s) => s.id === dialog.server) : undefined,
  );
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
        title="Leave {server?.name ?? 'this server'}?"
        confirm="Leave"
        onconfirm={async () => {
          if (call.server === dialog.server) await call.leave();
          await backend.leaveServer(dialog.server);
        }}
        {onclose}
      >
        Its messages are removed from this device. You need an invite to come back.
        {#if server?.owner}
          <p class="mt-2 text-amber-200">
            You created this server. Nobody else can manage its channels after you leave.
          </p>
        {/if}
      </Confirm>
    {/if}
  {/key}
{/if}
