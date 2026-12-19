import { writable } from 'svelte/store';

function createStore() {
    const { subscribe, update, set } = writable([]);

    return {
        subscribe,
        add(req) {
            update((list) => {
                if (list.some((r) => r.requester_id === req.requester_id)) return list;
                return [...list, req];
            });
        },
        remove(requesterId) {
            update((list) => list.filter((r) => r.requester_id !== requesterId));
        },
        clear() {
            set([]);
        },
    };
}

export const pending_requests_store = createStore();
