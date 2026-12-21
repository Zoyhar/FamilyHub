import type { components } from '../api/schema';

export type ListSnapshot = components['schemas']['ListSnapshot'];
export type ListItem = components['schemas']['ListItem'];
export type Mutation = components['schemas']['Mutation'];
export type ListKind = components['schemas']['ListKind'];
export type Comment = components['schemas']['Comment'];
export type Photo = components['schemas']['Photo'];

export type Lists = Map<string, ListSnapshot>;

function cloneList(l: ListSnapshot): ListSnapshot {
	return {
		...l,
		audience: [...l.audience],
		items: l.items.map((it) => ({ ...it })),
		reservations: l.reservations.map((r) => ({ ...r })),
		comments: l.comments.map((c) => ({ ...c })),
		photos: l.photos.map((p) => ({ ...p }))
	};
}

/** Deep enough copy that applying mutations never touches the stored snapshots. */
export function cloneLists(lists: Lists): Lists {
	return new Map([...lists].map(([id, l]) => [id, cloneList(l)]));
}

function dropFeedback(list: ListSnapshot, itemId: string): void {
	list.comments = list.comments.filter((c) => c.itemId !== itemId);
	list.photos = list.photos.filter((p) => p.itemId !== itemId);
}

function findFeedback<K extends 'comments' | 'photos'>(lists: Lists, key: K, id: string): { list: ListSnapshot; index: number } | null {
	for (const list of lists.values()) {
		const index = list[key].findIndex((x) => x.id === id);
		if (index >= 0) return { list, index };
	}
	return null;
}

function findItem(lists: Lists, itemId: string): { list: ListSnapshot; index: number } | null {
	for (const list of lists.values()) {
		const index = list.items.findIndex((it) => it.id === itemId);
		if (index >= 0) return { list, index };
	}
	return null;
}

/**
 * Applies one queued change to the local view, optimistically and in place.
 * It mirrors the server's rules only as far as the UI needs: the server stays the authority,
 * and its next snapshot replaces whatever was guessed here.
 */
export function applyMutation(lists: Lists, m: Mutation, me: string, now = new Date()): void {
	switch (m.type) {
		case 'createList': {
			if (lists.has(m.targetId) || !m.kind || !m.title) return;
			const gift = m.kind === 'gift';
			const recipient = gift ? (m.recipientId ?? me) : null;
			lists.set(m.targetId, {
				id: m.targetId,
				kind: m.kind,
				title: m.title,
				ownerId: me,
				recipientId: recipient,
				audience: m.audience ?? [],
				version: 0,
				canManage: true,
				canEditItems: true,
				canReserve: gift && recipient !== me,
				items: [],
				reservations: [],
				comments: [],
				photos: []
			});
			return;
		}
		case 'updateList': {
			const list = lists.get(m.targetId);
			if (!list) return;
			if (m.title !== undefined) list.title = m.title;
			if (m.audience !== undefined) list.audience = m.audience;
			return;
		}
		case 'deleteList':
			lists.delete(m.targetId);
			return;
		case 'createItem': {
			const list = m.listId ? lists.get(m.listId) : undefined;
			if (!list || list.items.some((it) => it.id === m.targetId) || !m.text || !m.position) return;
			list.items.push({
				id: m.targetId,
				text: m.text,
				checked: list.kind !== 'gift' && (m.checked ?? false),
				position: m.position,
				assigneeId: list.kind === 'todo' ? (m.assigneeId ?? null) : null,
				dueDate: list.kind === 'todo' ? (m.dueDate ?? null) : null,
				archived: false,
				createdBy: me,
				updatedAt: now.toISOString()
			});
			return;
		}
		case 'updateItem': {
			const found = findItem(lists, m.targetId);
			if (!found) return;
			const item = found.list.items[found.index];
			if (m.text !== undefined) item.text = m.text;
			if (m.checked !== undefined && found.list.kind !== 'gift') item.checked = m.checked;
			if (m.position !== undefined) item.position = m.position;
			if (found.list.kind === 'todo') {
				if (m.assigneeId !== undefined) item.assigneeId = m.assigneeId;
				if (m.dueDate !== undefined) item.dueDate = m.dueDate;
			}
			item.updatedAt = now.toISOString();
			return;
		}
		case 'deleteItem': {
			const found = findItem(lists, m.targetId);
			if (!found) return;
			const { list, index } = found;
			const reserved = list.reservations.some((r) => r.itemId === m.targetId);
			if (reserved) list.items[index].archived = true;
			else {
				list.items.splice(index, 1);
				dropFeedback(list, m.targetId);
			}
			return;
		}
		case 'reserveItem': {
			const found = findItem(lists, m.targetId);
			if (!found || found.list.reservations.some((r) => r.itemId === m.targetId)) return;
			found.list.reservations.push({ itemId: m.targetId, reservedBy: me });
			return;
		}
		case 'unreserveItem': {
			const found = findItem(lists, m.targetId);
			if (!found) return;
			const { list, index } = found;
			const before = list.reservations.length;
			list.reservations = list.reservations.filter((r) => !(r.itemId === m.targetId && r.reservedBy === me));
			if (list.reservations.length < before && list.items[index].archived) {
				list.items.splice(index, 1);
				dropFeedback(list, m.targetId);
			}
			return;
		}
		case 'addComment': {
			const found = m.itemId ? findItem(lists, m.itemId) : null;
			const text = m.text?.trim();
			if (!found || !text || found.list.comments.some((c) => c.id === m.targetId)) return;
			found.list.comments.push({
				id: m.targetId,
				itemId: m.itemId!,
				authorId: me,
				text,
				createdAt: now.toISOString(),
				editedAt: null
			});
			return;
		}
		case 'editComment': {
			const found = findFeedback(lists, 'comments', m.targetId);
			const text = m.text?.trim();
			if (!found || !text) return;
			const comment = found.list.comments[found.index];
			comment.text = text;
			comment.editedAt = now.toISOString();
			return;
		}
		case 'deleteComment':
		case 'deletePhoto': {
			const key = m.type === 'deleteComment' ? 'comments' : 'photos';
			const found = findFeedback(lists, key, m.targetId);
			found?.list[key].splice(found.index, 1);
			return;
		}
	}
}

/** The view the user sees: server snapshots with the not-yet-acknowledged changes on top. */
export function viewOf(base: Lists, pending: Mutation[], me: string): Lists {
	const view = cloneLists(base);
	for (const m of pending) {
		try {
			applyMutation(view, m, me);
		} catch (error) {
			// Only the preview of this change is lost: it is still sent, and the server decides.
			console.warn(`change ${m.id} can't be previewed`, error);
		}
	}
	return view;
}
