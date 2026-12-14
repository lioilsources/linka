import { describe, expect, it } from 'vitest';
import { initialCore, reduce, reduceAll, MAX_HINTS } from '../state/reducer';
import type { Envelope } from '../types';

let n = 0;
const ev = (type: string, data: object, call?: string, st = 100): Envelope => ({
	id: ++n,
	run: 1,
	ts: '',
	st,
	beat: 'B5',
	type,
	call,
	data
});
const started = ev(
	'call.started',
	{ agent: { id: 'a', name: 'Petr N', short: 'Petr N.' }, customer: { name: 'x', customer_no: '1', region: 'praha', device: null, firmware: null, tariff: null }, hero: 'H2', audio: null },
	'c1'
);
const hint = (id: string, replaces: string | null = null, score = 0.8) =>
	ev('assist.hint', { hint_id: id, solution_id: 's', source: 'call', verified: false, title: id, steps: [], source_call: 'c0', agent_name: 'Jana K.', age_s: 120, score, replaces }, 'c1');

describe('reducer', () => {
	it('does not mutate input state', () => {
		const s0 = initialCore();
		const frozen = JSON.stringify(s0);
		reduce(s0, started);
		expect(JSON.stringify(s0)).toBe(frozen);
	});

	it('keeps at most two hint cards, newest first, and honours replaces', () => {
		let s = reduceAll(initialCore(), [started, hint('h1'), hint('h2'), hint('h3')]);
		expect(s.calls.c1.hints.map((h) => h.hint_id)).toEqual(['h3', 'h2']);
		expect(s.calls.c1.hints.length).toBe(MAX_HINTS);
		s = reduce(s, hint('h4', 'h3'));
		expect(s.calls.c1.hints.map((h) => h.hint_id)).toEqual(['h4', 'h2']);
		expect(s.calls.c1.hintLog).toHaveLength(4);
	});

	it('keeps the best match on top when a weaker card arrives later', () => {
		const s = reduceAll(initialCore(), [started, hint('strong', null, 0.9), hint('weak', null, 0.82)]);
		expect(s.calls.c1.hints.map((h) => h.hint_id)).toEqual(['strong', 'weak']);
	});

	it('replaces segments with the same seq and keeps order', () => {
		const seg = (seq: number, text: string) => ev('transcript.segment', { seq, speaker: 'customer', t0: seq, t1: seq + 1, text }, 'c1');
		const s = reduceAll(initialCore(), [started, seg(2, 'b'), seg(1, 'a'), seg(2, 'B')]);
		expect(s.calls.c1.segments.map((x) => x.text)).toEqual(['a', 'B']);
	});

	it('newer runbook draft replaces older and drops stale approval', () => {
		const d = (v: number) => ev('runbook.drafted', { runbook_id: 'RB-1', version: v, cluster_id: 'cl', title: 't', applies_when: [], steps: [], verify: '', escalate_when: '', customer_message: '' });
		let s = reduceAll(initialCore(), [d(1), ev('runbook.approved', { runbook_id: 'RB-1', version: 1, by: 'x' })]);
		expect(s.runbooks['RB-1'].approved?.by).toBe('x');
		s = reduce(s, d(2));
		expect(s.runbooks['RB-1'].version).toBe(2);
		expect(s.runbooks['RB-1'].approved).toBeNull();
		s = reduce(s, d(1));
		expect(s.runbooks['RB-1'].version).toBe(2);
	});

	it('events for unknown calls are ignored', () => {
		const s = reduce(initialCore(), ev('call.ended', { duration_s: 3 }, 'nope'));
		expect(s.calls).toEqual({});
	});
});
