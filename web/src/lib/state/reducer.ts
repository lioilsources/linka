import { is } from '../events';
import type {
	Analysis,
	AudienceQuestionData,
	CallCompletedData,
	CallStartedData,
	ClusterData,
	Envelope,
	GpuSampleData,
	HintData,
	IncidentData,
	LiveStateData,
	MetricsSnapshotData,
	Mode,
	PipelineStageData,
	RagIndexedData,
	RunbookApprovedData,
	RunbookDraftedData,
	SegmentData,
	StageName,
	StoryBeatData
} from '../types';

/** Max hint cards shown at once (plan §7.2). */
export const MAX_HINTS = 2;

export interface StageInfo {
	startedAt?: number; // st
	done?: PipelineStageData;
}

export interface ShownHint extends HintData {
	/** Scenario time when the hint arrived. */
	at_st: number;
	/** Seconds into the call when it arrived (last segment t1), if known. */
	at_call_s: number | null;
}

export interface LiveCall {
	id: string;
	started: CallStartedData;
	startedSt: number;
	segments: SegmentData[];
	hints: ShownHint[];
	/** Every hint ever shown in this call (for flow metrics). */
	hintLog: ShownHint[];
	liveStates: (LiveStateData & { at_s: number | null })[];
	ended: { duration_s: number; st: number } | null;
	stages: Partial<Record<StageName, StageInfo>>;
	analysis: Analysis | null;
	analysisLatencyMs: number | null;
	indexed: (RagIndexedData & { st: number }) | null;
	completed: CallCompletedData | null;
}

export interface CompletedRow extends CallCompletedData {
	id: string;
}

export interface RunbookState extends RunbookDraftedData {
	draftedSt: number;
	approved: (RunbookApprovedData & { st: number }) | null;
}

export interface CoreState {
	run: number;
	lastId: number;
	mode: Mode;
	beat: StoryBeatData | null;
	beatSt: number | null;
	st: number | null;
	speed: number;
	gpu: GpuSampleData | null;
	calls: Record<string, LiveCall>;
	/** Order of live calls by call.started. */
	callOrder: string[];
	completed: CompletedRow[];
	clusters: Record<string, ClusterData>;
	incidents: (IncidentData & { st: number })[];
	runbooks: Record<string, RunbookState>;
	metrics: MetricsSnapshotData | null;
	deflected: Record<string, number>;
	questions: AudienceQuestionData[];
}

export function initialCore(run = 0, mode: Mode = 'live'): CoreState {
	return {
		run,
		lastId: 0,
		mode,
		beat: null,
		beatSt: null,
		st: null,
		speed: 1,
		gpu: null,
		calls: {},
		callOrder: [],
		completed: [],
		clusters: {},
		incidents: [],
		runbooks: {},
		metrics: null,
		deflected: {},
		questions: []
	};
}

function updateCall(s: CoreState, id: string | undefined, fn: (c: LiveCall) => LiveCall): CoreState {
	if (!id) return s;
	const c = s.calls[id];
	if (!c) return s;
	return { ...s, calls: { ...s.calls, [id]: fn(c) } };
}

/**
 * Pure reducer: (state, envelope) → state. Unknown types are ignored.
 * Never mutates its input.
 */
export function reduce(prev: CoreState, e: Envelope): CoreState {
	let s: CoreState = { ...prev, lastId: Math.max(prev.lastId, e.id) };
	if (typeof e.st === 'number' && e.type !== 'call.completed') s.st = e.st;

	if (is(e, 'story.beat')) {
		return { ...s, beat: e.data, beatSt: e.st, mode: e.data.mode ?? s.mode };
	}
	if (is(e, 'clock.tick')) {
		return { ...s, st: e.data.st, speed: e.data.speed };
	}
	if (is(e, 'gpu.sample')) {
		return { ...s, gpu: e.data };
	}
	if (is(e, 'call.started')) {
		if (!e.call) return s;
		const call: LiveCall = {
			id: e.call,
			started: e.data,
			startedSt: e.st,
			segments: [],
			hints: [],
			hintLog: [],
			liveStates: [],
			ended: null,
			stages: {},
			analysis: null,
			analysisLatencyMs: null,
			indexed: null,
			completed: null
		};
		return {
			...s,
			calls: { ...s.calls, [e.call]: call },
			callOrder: s.callOrder.includes(e.call) ? s.callOrder : [...s.callOrder, e.call]
		};
	}
	if (is(e, 'transcript.segment')) {
		const d = e.data;
		return updateCall(s, e.call, (c) => {
			const segs = c.segments.filter((x) => x.seq !== d.seq);
			segs.push(d);
			segs.sort((a, b) => a.seq - b.seq);
			return { ...c, segments: segs };
		});
	}
	if (is(e, 'assist.hint')) {
		const d = e.data;
		return updateCall(s, e.call, (c) => {
			const lastT = c.segments.length ? c.segments[c.segments.length - 1].t1 : null;
			const h: ShownHint = { ...d, at_st: e.st, at_call_s: lastT };
			let hints = c.hints.filter((x) => x.hint_id !== d.hint_id && x.hint_id !== d.replaces);
			// Best match on top: a later, weaker card must not push the strong one down.
			hints = [h, ...hints].sort((a, b) => b.score - a.score).slice(0, MAX_HINTS);
			return { ...c, hints, hintLog: [...c.hintLog, h] };
		});
	}
	if (is(e, 'call.live_state')) {
		const d = e.data;
		return updateCall(s, e.call, (c) => {
			const lastT = c.segments.length ? c.segments[c.segments.length - 1].t1 : null;
			return { ...c, liveStates: [...c.liveStates, { ...d, at_s: lastT }] };
		});
	}
	if (is(e, 'call.ended')) {
		const d = e.data;
		return updateCall(s, e.call, (c) => ({ ...c, ended: { duration_s: d.duration_s, st: e.st } }));
	}
	if (is(e, 'pipeline.stage')) {
		const d = e.data;
		return updateCall(s, e.call, (c) => {
			const cur = c.stages[d.stage] ?? {};
			const next: StageInfo = d.status === 'start' ? { ...cur, startedAt: e.st } : { ...cur, done: d };
			return { ...c, stages: { ...c.stages, [d.stage]: next } };
		});
	}
	if (is(e, 'call.analyzed')) {
		const d = e.data;
		return updateCall(s, e.call, (c) => ({ ...c, analysis: d.analysis, analysisLatencyMs: d.latency_ms }));
	}
	if (is(e, 'rag.indexed')) {
		const d = e.data;
		return updateCall(s, e.call, (c) => ({ ...c, indexed: { ...d, st: e.st } }));
	}
	if (is(e, 'call.completed')) {
		if (!e.call) return s;
		const row: CompletedRow = { ...e.data, id: e.call };
		s = { ...s, completed: [...s.completed, row] };
		return updateCall(s, e.call, (c) => ({ ...c, completed: e.data }));
	}
	if (is(e, 'cluster.updated')) {
		return { ...s, clusters: { ...s.clusters, [e.data.cluster_id]: e.data } };
	}
	if (is(e, 'incident.detected')) {
		const d = { ...e.data, st: e.st };
		const others = s.incidents.filter((x) => x.incident_id !== d.incident_id);
		return { ...s, incidents: [...others, d] };
	}
	if (is(e, 'runbook.drafted')) {
		const d = e.data;
		const cur = s.runbooks[d.runbook_id];
		if (cur && cur.version > d.version) return s;
		// A newer draft replaces the previous one; approval applies to a version.
		const approved = cur?.approved && (cur.approved.version ?? cur.version) >= d.version ? cur.approved : null;
		return { ...s, runbooks: { ...s.runbooks, [d.runbook_id]: { ...d, draftedSt: e.st, approved } } };
	}
	if (is(e, 'runbook.approved')) {
		const d = e.data;
		const cur = s.runbooks[d.runbook_id];
		if (!cur) return s;
		return {
			...s,
			runbooks: { ...s.runbooks, [d.runbook_id]: { ...cur, approved: { ...d, st: e.st } } }
		};
	}
	if (is(e, 'metrics.snapshot')) {
		return { ...s, metrics: e.data };
	}
	if (is(e, 'bot.deflected')) {
		const n = e.data.count ?? 1;
		return { ...s, deflected: { ...s.deflected, [e.data.cluster_id]: (s.deflected[e.data.cluster_id] ?? 0) + n } };
	}
	if (is(e, 'audience.question')) {
		const d = e.data;
		const others = s.questions.filter((q) => q.qid !== d.qid);
		return { ...s, questions: [...others, d] };
	}
	return s;
}

export function reduceAll(s: CoreState, events: Envelope[]): CoreState {
	let out = s;
	for (const e of events) out = reduce(out, e);
	return out;
}
