import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';

/**
 * Phones keep copies of server data. After an update, those copies still have the old shape, and a
 * field the new code relies on may be missing. This test fails whenever a stored shape changes, so
 * that the change comes with a plan for the copies already out there:
 *
 * - `localDb` (lists, calendars, events, outbox): add a `this.version(n)` in lists/db.ts that clears
 *   or upgrades the affected tables. Never clear `outbox` or `uploads`: they hold unsent changes.
 * - `answers` (cached GET answers and the profile): number CACHE_PREFIX in api/client.ts.
 *
 * A new optional field needs neither. Then copy the received values below.
 */
const RECORDED = {
	localDb: { version: 5, shape: 'b580b35651ee' },
	answers: { version: 1, shape: '27d96c274c4a' }
};

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');

/** Fingerprint of API types and all types they refer to, ignoring comments and layout. */
function shapeOf(...roots: string[]): string {
	const source = ts.createSourceFile('schema.d.ts', read('./api/schema.d.ts'), ts.ScriptTarget.Latest, true);
	const printer = ts.createPrinter({ removeComments: true });
	const types = new Map<string, string>();
	const visit = (node: ts.Node, path: string[]): void => {
		const name = ts.isInterfaceDeclaration(node) || ts.isPropertySignature(node) ? node.name.getText().replaceAll(/['"]/g, '') : undefined;
		const here = name ? [...path, name] : path;
		if (here.length === 3 && here[0] === 'components' && here[1] === 'schemas') {
			types.set(name!, printer.printNode(ts.EmitHint.Unspecified, node, source).replaceAll(/\s+/g, ' '));
		} else ts.forEachChild(node, (child) => visit(child, here));
	};
	visit(source, []);

	const seen = new Set<string>();
	const follow = (name: string) => {
		if (seen.has(name)) return;
		const text = types.get(name);
		if (!text) throw new Error(`${name} is not in the API`);
		seen.add(name);
		for (const [, ref] of text.matchAll(/components\["schemas"\]\["(\w+)"\]/g)) follow(ref);
	};
	roots.forEach(follow);
	const all = [...seen].sort().map((n) => types.get(n));
	return createHash('sha256').update(all.join('\n')).digest('hex').slice(0, 12);
}

describe('data kept on phones', () => {
	it('changes shape only together with its version', () => {
		const versions = [...read('./lists/db.ts').matchAll(/this\.version\((\d+)\)/g)].map((m) => Number(m[1]));
		const cache = /CACHE_PREFIX = `\$\{CACHE_FAMILY\}(\d*):`/.exec(read('./api/client.ts'));
		expect({
			localDb: { version: Math.max(...versions), shape: shapeOf('ListSnapshot', 'Calendar', 'Mutation') },
			answers: { version: Number(cache![1] || 1), shape: shapeOf('Me', 'Person', 'Household', 'HouseholdSummary', 'Group', 'GroupSummary') }
		}).toEqual(RECORDED);
	});
});
