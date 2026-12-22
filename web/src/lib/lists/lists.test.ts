import { describe, expect, it } from 'vitest';
import { applyMutation, viewOf, type ListSnapshot, type Lists, type Mutation } from './apply';
import { compareItems, positionBetween } from './positions';

describe('positionBetween', () => {
	it('sorts between its neighbours', () => {
		const a = positionBetween(null, null);
		const b = positionBetween(a, null);
		const mid = positionBetween(a, b);
		const first = positionBetween(null, a);
		expect([first, a, mid, b]).toEqual([first, a, mid, b].slice().sort());
		expect(new Set([first, a, mid, b]).size).toBe(4);
	});

	it('keeps order through many inserts at the same spot', () => {
		const keys = [positionBetween(null, null)];
		let low: string | null = null;
		let high = keys[0];
		for (let i = 0; i < 200; i++) {
			const k = positionBetween(low, high);
			keys.push(k);
			low = k;
		}
		const sorted = keys.slice().sort();
		expect(new Set(keys).size).toBe(keys.length);
		expect(sorted[sorted.length - 1]).toBe(high);
		expect(keys.every((k) => /^[0-9A-Za-z]+$/.test(k) && k.length < 64)).toBe(true);
	});

	it('recovers from equal neighbours left by concurrent edits', () => {
		expect(positionBetween('V', 'V') > 'V').toBe(true);
		// A shopping list used for years: always in order, and never longer than the server takes (1000).
		for (const start of ['V', 'z'.repeat(64), `${'z'.repeat(63)}V`]) {
			let last = start;
			for (let i = 0; i < 10_000; i++) {
				const k = positionBetween(last, null);
				if (!(k > last) || k.endsWith('0')) throw new Error(`${k} after ${last}`);
				last = k;
			}
			expect(last.length).toBeLessThan(600);
		}
	});

	it('breaks ties by id, like the server', () => {
		const items = [
			{ position: 'V', id: 'b' },
			{ position: 'V', id: 'a' },
			{ position: 'U', id: 'z' }
		];
		expect(items.sort(compareItems).map((i) => i.id)).toEqual(['z', 'a', 'b']);
	});
});

const me = 'me';
const other = 'other';

function base(): Lists {
	const list: ListSnapshot = {
		id: 'L',
		kind: 'gift',
		title: 'Noël',
		ownerId: other,
		recipientId: other,
		audience: [],
		version: 3,
		canManage: false,
		canEditItems: false,
		canReserve: true,
		items: [
			{ id: 'i1', text: 'Lego', checked: false, position: 'V', assigneeId: null, dueDate: null, archived: false, createdBy: other, updatedAt: '' }
		],
		reservations: [],
		comments: [],
		photos: [{ id: 'p1', itemId: 'i1', uploadedBy: other, width: 10, height: 10, createdAt: '' }]
	};
	return new Map([[list.id, list]]);
}

const m = (type: Mutation['type'], targetId: string, extra: Partial<Mutation> = {}): Mutation => ({
	id: `${type}-${targetId}`,
	type,
	targetId,
	...extra
});

describe('viewOf', () => {
	it('applies pending changes without touching the stored snapshots', () => {
		const stored = base();
		const view = viewOf(stored, [m('reserveItem', 'i1')], me);
		expect(view.get('L')?.reservations).toEqual([{ itemId: 'i1', reservedBy: me }]);
		expect(stored.get('L')?.reservations).toEqual([]);
	});

	it('creates lists and items offline', () => {
		const view = viewOf(
			new Map(),
			[
				m('createList', 'N', { kind: 'shopping', title: 'Courses' }),
				m('createItem', 'x', { listId: 'N', text: 'Pain', position: 'V', dueDate: '2027-01-01' }),
				m('updateItem', 'x', { checked: true })
			],
			me
		);
		const list = view.get('N');
		expect(list?.canManage).toBe(true);
		expect(list?.items[0]).toMatchObject({ text: 'Pain', checked: true, dueDate: null });
	});

	it('archives a reserved gift instead of deleting it', () => {
		const lists = viewOf(base(), [m('reserveItem', 'i1'), m('deleteItem', 'i1')], me);
		expect(lists.get('L')?.items[0].archived).toBe(true);
		applyMutation(lists, m('unreserveItem', 'i1'), me);
		expect(lists.get('L')?.items).toHaveLength(0);
	});

	it('ignores changes to lists that are gone', () => {
		const lists = viewOf(base(), [m('deleteList', 'L'), m('updateItem', 'i1', { text: 'x' })], me);
		expect(lists.size).toBe(0);
	});

	it('adds, edits and deletes comments offline', () => {
		const view = viewOf(
			base(),
			[
				m('addComment', 'c1', { itemId: 'i1', text: ' Taille M ' }),
				m('addComment', 'c2', { itemId: 'i1', text: 'Rouge' }),
				m('editComment', 'c1', { text: 'Taille L' }),
				m('deleteComment', 'c2'),
				m('addComment', 'c3', { itemId: 'gone', text: 'x' })
			],
			me
		);
		const comments = view.get('L')?.comments ?? [];
		expect(comments).toHaveLength(1);
		expect(comments[0]).toMatchObject({ id: 'c1', text: 'Taille L', authorId: me });
		expect(comments[0].editedAt).not.toBeNull();
	});

	it('drops the photos and comments of a deleted item', () => {
		const view = viewOf(base(), [m('addComment', 'c1', { itemId: 'i1', text: 'x' }), m('deleteItem', 'i1')], me);
		expect(view.get('L')?.photos).toEqual([]);
		expect(view.get('L')?.comments).toEqual([]);
	});

	it('deletes photos', () => {
		expect(viewOf(base(), [m('deletePhoto', 'p1')], me).get('L')?.photos).toEqual([]);
	});
});
