<script lang="ts">
  import { GetChats } from "../../../wailsjs/go/controllers/ChatController";
  import {
    AcceptFriend,
    RejectFriend,
  } from "../../../wailsjs/go/controllers/SignalingController";
  import { EventsOn } from "../../../wailsjs/runtime/runtime";
  import List from "./List.svelte";
  import { selection_store } from "../../stores/selectionStore.js";
  import { pending_requests_store } from "../../stores/pendingRequestsStore.js";
  import SmallList from "./SmallList.svelte";
  import { onMount } from "svelte";

  export let small;
  export let fillSearchBoxAdd;
  let chats = [];
  let showChats = true;

  function getChats() {
    GetChats()
      .then((result) => {
        chats = result ?? [];
        if (chats.length > 0 && !$selection_store.name) {
          $selection_store = chats[0];
        }
      })
      .catch((err) => {
        console.error("failed to get chats, ", err);
      });
  }

  function acceptRequest(req) {
    AcceptFriend(req.requester_id)
      .then((chat) => {
        pending_requests_store.remove(req.requester_id);
        getChats();
        if (chat && chat.id) {
          selection_store.set({
            id: chat.id,
            name: chat.name,
            avatar: chat.avatar ?? "",
          });
        }
      })
      .catch((err) => console.error("AcceptFriend failed:", err));
  }

  function rejectRequest(req) {
    RejectFriend(req.requester_id)
      .then(() => pending_requests_store.remove(req.requester_id))
      .catch((err) => console.error("RejectFriend failed:", err));
  }

  function toggleShow() {
    showChats = !showChats;
  }

  onMount(() => {
    getChats();
    EventsOn("friend:request", (payload) => {
      pending_requests_store.add(payload);
    });
    EventsOn("friend:accepted", () => {
      // The outgoing-request side just got its friend persisted on the backend.
      getChats();
    });
  });
</script>

{#if small}
  <SmallList items={chats} />
{:else}
  {#if $pending_requests_store.length > 0}
    <p class="text-md inline-block ml-3 mt-1">Pending requests</p>
    {#each $pending_requests_store as req (req.requester_id)}
      <div
        class="mt-1 ml-2 mr-2 flex items-center text-[0.9rem] p-[0.3rem] rounded-md"
        style="background-color: rgba(17, 24, 39, 0.5);"
      >
        <span class="truncate">{req.requester_username}</span>
        <button
          class="ml-auto mr-1 px-2 rounded-md hover:bg-[rgba(255,255,255,0.08)]"
          on:click={() => acceptRequest(req)}
          title="Accept"
        >
          ✓
        </button>
        <button
          class="px-2 rounded-md hover:bg-[rgba(255,255,255,0.08)]"
          on:click={() => rejectRequest(req)}
          title="Reject"
        >
          ✕
        </button>
      </div>
    {/each}
  {/if}

  <button
    on:click={toggleShow}
    class="w-full flex items-center align-middle text-center mt-2 pt-0 pb-1 pl-3 cursor-pointer group"
  >
    <span
      class="inline-block transition-transform duration-150 ease-in-out"
      class:rotate-0={showChats}
      class:-rotate-90={!showChats}
    >
      <svg
        xmlns="http://www.w3.org/2000/svg"
        width="1em"
        height="1em"
        viewBox="0 0 16 16"
        ><path
          fill="white"
          fill-rule="evenodd"
          d="M2.97 5.47a.75.75 0 0 1 1.06 0L8 9.44l3.97-3.97a.75.75 0 1 1 1.06 1.06l-4.5 4.5a.75.75 0 0 1-1.06 0l-4.5-4.5a.75.75 0 0 1 0-1.06"
          clip-rule="evenodd"
        /></svg
      >
    </span>
    <p class="text-md inline-block ml-1">Friends</p>

    <span
      on:click={fillSearchBoxAdd}
      class="ml-auto w-5 transition-opacity duration-150 ease-in-out opacity-0 group-hover:opacity-100"
    >
      <svg
        xmlns="http://www.w3.org/2000/svg"
        width="1em"
        height="1em"
        viewBox="0 0 24 24"
        fill="currentColor"
        ><path d="M11 11V5H13V11H19V13H13V19H11V13H5V11H11Z"></path></svg
      >
    </span>
    <span
      class="mr-1 w-5 transition-opacity duration-150 ease-in-out opacity-0 group-hover:opacity-100"
    >
      <svg
        xmlns="http://www.w3.org/2000/svg"
        width="1.2em"
        height="1.2em"
        viewBox="0 0 24 24"
        ><g
          fill="none"
          stroke="white"
          stroke-linecap="round"
          stroke-linejoin="round"
          stroke-width="2"
          ><circle cx="12" cy="12" r="1" /><circle
            cx="19"
            cy="12"
            r="1"
          /><circle cx="5" cy="12" r="1" /></g
        ></svg
      >
    </span>
  </button>

  <List items={chats} bind:showItems={showChats} />
{/if}
