import type { CassetteHeader, Envelope, EventMap, KnownType } from './types';

// Minimal runtime validation: envelope shape + required keys per known type.
// Unknown types pass the envelope check and are ignored by the reducer.

const REQUIRED: Record<KnownType, string[]> = {
	'story.beat': ['index', 'id', 'title', 'mode'],
	'clock.tick': ['st', 'speed'],
	'call.started': ['agent', 'customer', 'hero'],
	'transcript.segment': ['seq', 'speaker', 't0', 't1', 'text'],
	'assist.hint': ['hint_id', 'solution_id', 'source', 'verified', 'title', 'steps', 'score'],
	'call.live_state': ['topic', 'issue_signature', 'sentiment'],
	'call.ended': ['duration_s'],
	'pipeline.stage': ['stage', 'status', 'ms', 'tokens_in', 'tokens_out'],
	'call.analyzed': ['analysis', 'latency_ms'],
	'rag.indexed': ['chunks', 'solution_id', 'ms_from_call_end'],
	'call.completed': ['topic', 'cluster_id', 'resolved', 'aht_s', 'source'],
	'cluster.updated': ['cluster_id', 'label', 'count', 'resolved_count', 'status'],
	'incident.detected': ['incident_id', 'cluster_id', 'title', 'explanation', 'affected', 'first_seen_st', 'count'],
	'runbook.drafted': ['runbook_id', 'version', 'cluster_id', 'title', 'steps'],
	'runbook.approved': ['runbook_id', 'by'],
	'gpu.sample': ['util', 'mem_used_gb', 'power_w'],
	'audience.question': ['qid', 'text', 'session'],
	'bot.deflected': ['cluster_id'],
	'metrics.snapshot': ['processed_live', 'processed_batch', 'index_p50_ms', 'index_p95_ms', 'hint_p50_ms']
};

export function isKnownType(t: string): t is KnownType {
	return Object.prototype.hasOwnProperty.call(REQUIRED, t);
}

export class EnvelopeError extends Error {}

function isObj(v: unknown): v is Record<string, unknown> {
	return typeof v === 'object' && v !== null && !Array.isArray(v);
}

/** Validate a parsed JSON value as an envelope. Throws EnvelopeError. */
export function toEnvelope(v: unknown): Envelope {
	if (!isObj(v)) throw new EnvelopeError('envelope is not an object');
	if (typeof v.id !== 'number') throw new EnvelopeError('id must be a number');
	if (typeof v.run !== 'number') throw new EnvelopeError('run must be a number');
	if (typeof v.type !== 'string') throw new EnvelopeError('type must be a string');
	if (typeof v.st !== 'number') throw new EnvelopeError('st must be a number');
	if (typeof v.beat !== 'string') throw new EnvelopeError('beat must be a string');
	if (!isObj(v.data)) throw new EnvelopeError(`data must be an object (${v.type})`);
	if (v.call !== undefined && typeof v.call !== 'string') throw new EnvelopeError('call must be a string');
	if (isKnownType(v.type)) {
		for (const k of REQUIRED[v.type]) {
			if (!(k in v.data)) throw new EnvelopeError(`${v.type}: missing data.${k}`);
		}
	}
	return v as unknown as Envelope;
}

export function parseEnvelope(line: string): Envelope {
	return toEnvelope(JSON.parse(line));
}

/** Narrow an envelope to a known type. */
export function is<K extends KnownType>(e: Envelope, type: K): e is Envelope<EventMap[K]> {
	return e.type === type;
}

export interface Cassette {
	header: CassetteHeader;
	events: Envelope[];
}

/** Parse a cassette: header line + envelopes with wall_ms (events.md "Kazeta"). */
export function parseCassette(text: string): Cassette {
	const lines = text.split('\n').filter((l) => l.trim() !== '');
	if (lines.length === 0) throw new EnvelopeError('empty cassette');
	const head = JSON.parse(lines[0]);
	if (!isObj(head) || head.kind !== 'cassette') throw new EnvelopeError('missing cassette header');
	const events: Envelope[] = [];
	let lastWall = 0;
	for (let i = 1; i < lines.length; i++) {
		const e = parseEnvelope(lines[i]);
		// Tolerate missing wall_ms by keeping order.
		const w = typeof e.wall_ms === 'number' ? e.wall_ms : lastWall;
		e.wall_ms = Math.max(w, lastWall);
		lastWall = e.wall_ms;
		events.push(e);
	}
	return { header: head as unknown as CassetteHeader, events };
}
