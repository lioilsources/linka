import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { isKnownType, parseCassette, parseEnvelope, toEnvelope } from '../events';
import { initialCore, reduceAll } from '../state/reducer';
import type { Analysis, Envelope } from '../types';

const ROOT = join(__dirname, '..', '..', '..', '..');
const samples = readFileSync(join(ROOT, 'contracts', 'samples.jsonl'), 'utf8')
	.split('\n')
	.filter((l) => l.trim());
const schema = JSON.parse(readFileSync(join(ROOT, 'contracts', 'analysis.schema.json'), 'utf8'));

/** Check an analysis object against analysis.schema.json (required keys, enums, bounds). */
function checkAnalysis(a: Analysis) {
	const props = schema.properties as Record<string, { enum?: string[]; maxItems?: number }>;
	for (const k of schema.required as string[]) expect(a, `analysis.${k}`).toHaveProperty(k);
	for (const k of Object.keys(a)) expect(props, `unexpected analysis.${k}`).toHaveProperty(k);
	expect(props.topic.enum).toContain(a.topic);
	expect(props.resolution_type.enum).toContain(a.resolution_type);
	expect(a.qa).toHaveLength(6);
	const items = schema.properties.qa.items.properties.item.enum as string[];
	for (const q of a.qa) expect(items).toContain(q.item);
	expect(a.resolution_steps.length).toBeLessThanOrEqual(6);
	expect(a.symptoms.length).toBeLessThanOrEqual(3);
}

describe('contracts/samples.jsonl', () => {
	it('every sample parses into an envelope of a known type', () => {
		expect(samples.length).toBeGreaterThan(10);
		for (const line of samples) {
			const e = parseEnvelope(line);
			expect(isKnownType(e.type), e.type).toBe(true);
		}
	});

	it('call.analyzed samples match analysis.schema.json', () => {
		const an = samples.map(parseEnvelope).filter((e) => e.type === 'call.analyzed');
		expect(an.length).toBeGreaterThan(0);
		for (const e of an) checkAnalysis((e.data as { analysis: Analysis }).analysis);
	});

	it('reduces all samples into a coherent state', () => {
		const s = reduceAll(initialCore(1), samples.map(parseEnvelope));
		expect(s.beat?.id).toBe('B1'); // samples carry no story.beat after B1
		const h1 = s.calls['c-00412'];
		expect(h1.started.hero).toBe('H1');
		expect(h1.segments.map((x) => x.seq)).toEqual([1, 2]);
		expect(h1.ended?.duration_s).toBe(158.4);
		expect(h1.analysis?.qa.find((q) => q.item === 'identity_check')?.pass).toBe(false);
		expect(h1.indexed?.ms_from_call_end).toBe(4100);
		expect(h1.stages.analysis?.done?.tokens_out).toBe(512);
		expect(s.completed.map((r) => r.id)).toEqual(['c-00007', 'c-00412']);
		expect(s.clusters['cl-A1'].status).toBe('emerging');
		expect(s.incidents[0].count).toBe(23);
		expect(s.runbooks['RB-1'].approved?.by).toBe('publikum');
		expect(s.metrics?.hint_p50_ms).toBe(84);
		expect(s.gpu?.util).toBe(12.5);
	});

	it('ignores unknown event types and rejects broken envelopes', () => {
		const unknown: Envelope = { id: 99, run: 1, ts: '', st: 1, beat: 'B0', type: 'future.thing', data: { x: 1 } };
		const s0 = initialCore(1);
		const s1 = reduceAll(s0, [toEnvelope(unknown)]);
		expect(s1.lastId).toBe(99);
		expect(s1.calls).toEqual({});
		expect(() => parseEnvelope('{"id":1}')).toThrow();
		expect(() => toEnvelope({ id: 1, run: 1, st: 0, beat: 'B0', type: 'call.ended', data: {} })).toThrow(/duration_s/);
	});
});

describe('dev cassette (static/dev)', () => {
	const dev = join(ROOT, 'web', 'static', 'dev');
	const text = readFileSync(join(dev, 'cassette-dev.jsonl'), 'utf8');

	it('parses, has monotonic ids and wall_ms, and runs the whole story', () => {
		const c = parseCassette(text);
		expect(c.header.kind).toBe('cassette');
		for (let i = 1; i < c.events.length; i++) {
			expect(c.events[i].id).toBeGreaterThan(c.events[i - 1].id);
			expect(c.events[i].wall_ms!).toBeGreaterThanOrEqual(c.events[i - 1].wall_ms!);
		}
		const beats = c.events.filter((e) => e.type === 'story.beat').map((e) => (e.data as { id: string }).id);
		expect(beats).toEqual(['B0', 'B1', 'B2', 'B3', 'B4', 'B5', 'B6', 'B7', 'B8']);
		const s = reduceAll(initialCore(7), c.events);
		expect(s.calls['c-00431'].hints[0].source_call).toBe('c-00412');
		expect(s.runbooks['RB-1'].approved).not.toBeNull();
		expect(s.incidents).toHaveLength(1);
		checkAnalysis(s.calls['c-00412'].analysis!);
	});

	it('call details and qa cache are consistent with the cassette', () => {
		const h1 = JSON.parse(readFileSync(join(dev, 'calls', 'c-00412.json'), 'utf8'));
		checkAnalysis(h1.analysis);
		expect(h1.questions).toHaveLength(4);
		expect(JSON.stringify(h1.masked_segments)).not.toContain('81234567');
		const qa = JSON.parse(readFileSync(join(dev, 'qa_cache.json'), 'utf8'));
		for (const q of h1.questions) expect(qa).toHaveProperty([`call:c-00412:${q}`]);
		const segSeqs = new Set(h1.segments.map((s: { seq: number }) => s.seq));
		for (const q of h1.questions) {
			for (const c of qa[`call:c-00412:${q}`].citations.items) expect(segSeqs.has(c.seq)).toBe(true);
		}
	});
});
