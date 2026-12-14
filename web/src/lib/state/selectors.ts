import type { AppStateJson, Baseline, HintData } from '../types';
import type { CompletedRow, CoreState, LiveCall, RunbookState } from './reducer';

export type StepId = 1 | 2 | 3 | 4 | 5;

export const STEPS: { id: StepId; label: string }[] = [
	{ id: 1, label: 'Poslechni' },
	{ id: 2, label: 'Zeptej se' },
	{ id: 3, label: 'Zhodnocení' },
	{ id: 4, label: 'Co se stalo potom' },
	{ id: 5, label: 'Velký obraz' }
];

const BEAT_STEP: Record<string, StepId> = { B1: 1, B2: 2, B3: 3, B4: 4, B5: 1 };

/** Which story step a beat shows by default (plan §10). */
export function stepForBeat(beat: { id: string; call?: string | null } | null): StepId {
	if (!beat) return 5;
	if (BEAT_STEP[beat.id]) return BEAT_STEP[beat.id];
	if (beat.call) return 1;
	return 5;
}

// ---- formatting ----

export function fmtClock(st: number | null | undefined, withSeconds = true): string {
	if (st == null || !Number.isFinite(st)) return '—';
	const t = Math.max(0, Math.floor(st));
	const h = Math.floor(t / 3600) % 24;
	const m = Math.floor((t % 3600) / 60);
	const s = t % 60;
	const hm = `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`;
	return withSeconds ? `${hm}:${String(s).padStart(2, '0')}` : hm;
}

export function fmtDur(sec: number | null | undefined): string {
	if (sec == null || !Number.isFinite(sec)) return '—';
	const t = Math.max(0, Math.round(sec));
	return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`;
}

const nf1 = new Intl.NumberFormat('cs-CZ', { maximumFractionDigits: 1, minimumFractionDigits: 1 });
const nf0 = new Intl.NumberFormat('cs-CZ', { maximumFractionDigits: 0 });
const nf2 = new Intl.NumberFormat('cs-CZ', { maximumFractionDigits: 2, minimumFractionDigits: 2 });

export function fmtNum(n: number | null | undefined, digits: 0 | 1 | 2 = 0): string {
	if (n == null || !Number.isFinite(n)) return '—';
	return (digits === 0 ? nf0 : digits === 1 ? nf1 : nf2).format(n);
}

/** ms → "4,1 s" or "84 ms". */
export function fmtMs(ms: number | null | undefined): string {
	if (ms == null || !Number.isFinite(ms)) return '—';
	if (ms < 1000) return `${nf0.format(ms)} ms`;
	return `${nf1.format(ms / 1000)} s`;
}

export function fmtAge(ageS: number | null | undefined): string {
	if (ageS == null) return '';
	if (ageS < 60) return 'před chvílí';
	const m = Math.round(ageS / 60);
	if (m < 60) return `před ${m} min`;
	const h = Math.round(m / 60);
	return `před ${h} h`;
}

/** Czech past tense agrees with gender; guess from the name (fictional agents). */
export function solvedVerb(name: string | null): string {
	if (!name) return 'Vyřešil';
	const first = name.split(/\s+/)[0] ?? '';
	return /a$/i.test(first) ? 'Vyřešila' : 'Vyřešil';
}

/** Source line of a hint card (plan §7.2 copy). */
export function hintSourceLine(h: HintData, approvedRunbookIds: string[] = []): string {
	if (h.source === 'runbook') {
		const rb = h.solution_id.replace(/^sol-/, '');
		const id = approvedRunbookIds.find((x) => rb.includes(x)) ?? rb;
		return `Runbook ${id} · ${h.verified ? 'schváleno' : 'ke schválení'}`;
	}
	if (h.source === 'kb') return `Znalostní báze · ${h.verified ? 'ověřeno' : 'neověřeno'}`;
	const who = h.agent_name ?? 'kolega';
	const age = fmtAge(h.age_s);
	return `${solvedVerb(h.agent_name)} ${who}${age ? ' ' + age : ''} · ${h.verified ? 'ověřeno' : 'neověřeno'}`;
}

export function label(list: { id: string; label: string }[] | undefined, id: string | null | undefined): string {
	if (!id) return '—';
	return list?.find((x) => x.id === id)?.label ?? id;
}

// ---- call focus ----

export function liveCalls(core: CoreState): LiveCall[] {
	return core.callOrder.map((id) => core.calls[id]).filter(Boolean);
}

/** Call shown in the Hovor view. */
export function stageCall(core: CoreState): LiveCall | null {
	const id = core.beat?.call;
	if (id && core.calls[id]) return core.calls[id];
	const all = liveCalls(core);
	return all[all.length - 1] ?? null;
}

/** Last call that ended (Ask, Review). */
export function lastEndedCall(core: CoreState): LiveCall | null {
	const all = liveCalls(core).filter((c) => c.ended);
	return all[all.length - 1] ?? stageCall(core);
}

/** The call whose knowledge journey the flow shows: first indexed live call. */
export function flowCall(core: CoreState): LiveCall | null {
	const all = liveCalls(core);
	return all.find((c) => c.indexed) ?? lastEndedCall(core);
}

/** First hint in a later call that came from `callId`. */
export function hintFromCall(core: CoreState, callId: string): { call: LiveCall; hint: LiveCall['hintLog'][number] } | null {
	for (const c of liveCalls(core)) {
		if (c.id === callId) continue;
		const h = c.hintLog.find((x) => x.source_call === callId);
		if (h) return { call: c, hint: h };
	}
	return null;
}

export function runbookForCluster(core: CoreState, clusterId: string | null | undefined): RunbookState | null {
	if (!clusterId) return null;
	return Object.values(core.runbooks).find((r) => r.cluster_id === clusterId) ?? null;
}

export function latestRunbook(core: CoreState): RunbookState | null {
	const all = Object.values(core.runbooks);
	return all.sort((a, b) => b.draftedSt - a.draftedSt)[0] ?? null;
}

export function approvedRunbookIds(core: CoreState): string[] {
	return Object.values(core.runbooks)
		.filter((r) => r.approved)
		.map((r) => r.runbook_id);
}

// ---- dashboard ----

export interface VolumePoint {
	st: number;
	count: number;
	p10: number | null;
	p50: number | null;
	p90: number | null;
}

/** Calls per bucket (by st_end) against the baseline band, up to `now`. */
export function volumeSeries(rows: CompletedRow[], baseline: Baseline, now: number | null): VolumePoint[] {
	const b = baseline.bucket_s || 300;
	const buckets = baseline.buckets;
	if (!buckets.length) return [];
	const from = buckets[0].st;
	const counts = new Map<number, number>();
	for (const r of rows) {
		const k = Math.floor((r.st_end - from) / b);
		if (k < 0) continue;
		counts.set(k, (counts.get(k) ?? 0) + 1);
	}
	return buckets.map((x, i) => {
		// Only buckets that are complete: a half-filled bucket would fake a drop.
		const reached = now != null && x.st + b <= now;
		return {
			st: x.st,
			count: reached ? (counts.get(i) ?? 0) : NaN,
			p10: x.p10,
			p50: x.p50,
			p90: x.p90
		};
	});
}

/** First completed bucket above p90 by a margin. */
export function spikeBucket(series: VolumePoint[], factor = 1.4): VolumePoint | null {
	return series.find((p) => Number.isFinite(p.count) && p.p90 != null && p.count > p.p90 * factor) ?? null;
}

export interface TopicShare {
	topic: string;
	now: number;
	normal: number;
	count: number;
}

/** Topic shares in the last `windowS` of scenario time vs. baseline share. */
export function topicShares(rows: CompletedRow[], baseline: Baseline, now: number | null, windowS = 1800): TopicShare[] {
	const recent = now == null ? rows : rows.filter((r) => r.st_end > now - windowS && r.st_end <= now);
	const total = recent.length;
	const counts = new Map<string, number>();
	for (const r of recent) counts.set(r.topic, (counts.get(r.topic) ?? 0) + 1);
	const topics = new Set([...Object.keys(baseline.topic_share), ...counts.keys()]);
	return [...topics]
		.map((t) => ({
			topic: t,
			count: counts.get(t) ?? 0,
			now: total ? (counts.get(t) ?? 0) / total : 0,
			normal: baseline.topic_share[t] ?? 0
		}))
		.sort((a, b) => b.now - a.now || b.normal - a.normal);
}

export type IncidentPhase = 'pre_fix' | 'post_hint' | 'post_runbook';
export const PHASES: IncidentPhase[] = ['pre_fix', 'post_hint', 'post_runbook'];

/** Mean handle time per incident phase from completed calls (modelled data). */
export function ahtByPhase(rows: CompletedRow[], incident: string): Record<IncidentPhase, { mean: number | null; n: number }> {
	const out = {} as Record<IncidentPhase, { mean: number | null; n: number }>;
	for (const p of PHASES) {
		const xs = rows.filter((r) => r.incident === incident && r.phase === p).map((r) => r.aht_s);
		out[p] = { n: xs.length, mean: xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : null };
	}
	return out;
}

export type IncidentStatus = 'colleague' | 'drafted' | 'published' | 'none';

export function incidentStatus(core: CoreState, clusterId: string): IncidentStatus {
	const rb = runbookForCluster(core, clusterId);
	if (rb?.approved) return 'published';
	if (rb) return 'drafted';
	const cl = core.clusters[clusterId];
	if (cl && cl.resolved_count > 0) return 'colleague';
	return 'none';
}

/** Read calls/hour from report/bench.json; prefers the figure that includes speech-to-text (whole call). */
export function benchCallsPerHour(state: AppStateJson | null): number | null {
	const b = state?.measured?.bench as Record<string, unknown> | null | undefined;
	if (!b) return null;
	for (const k of ['calls_per_hour_with_asr', 'calls_per_hour', 'calls_per_h', 'calls_per_hour_per_gpu']) {
		const v = b[k];
		if (typeof v === 'number' && v > 0) return v;
	}
	return null;
}

/** A positive number from report/bench.json, or null. */
export function benchNumber(state: AppStateJson | null, key: string): number | null {
	const v = (state?.measured?.bench as Record<string, unknown> | null | undefined)?.[key];
	return typeof v === 'number' && v > 0 ? v : null;
}

/** Kč per call = GPU price per hour ÷ measured calls per hour. Null when unmeasured. */
export function czkPerCall(state: AppStateJson | null): number | null {
	const price = state?.config?.gpu_price_czk_per_hour;
	const cph = benchCallsPerHour(state);
	if (price == null || cph == null) return null;
	return price / cph;
}

export interface Processed {
	live: number;
	batch: number;
}

export function processed(core: CoreState): Processed {
	let live = 0;
	let batch = 0;
	for (const r of core.completed) {
		if (r.source === 'live') live++;
		else batch++;
	}
	const m = core.metrics;
	return { live: Math.max(live, m?.processed_live ?? 0), batch: Math.max(batch, m?.processed_batch ?? 0) };
}

/** Sentiment curve points (x = seq) from analysis + live states. */
export function sentimentCurve(
	segCount: number,
	s: { start: number; end: number; turning_point_seq: number | null }
): { seq: number; v: number }[] {
	const n = Math.max(segCount, 2);
	const tp = s.turning_point_seq ?? Math.round(n / 2);
	const pts: { seq: number; v: number }[] = [];
	for (let i = 1; i <= n; i++) {
		let v: number;
		if (i <= tp - 2) v = s.start;
		else if (i >= tp + 2) v = s.end;
		else {
			const k = (i - (tp - 2)) / 4;
			v = s.start + (s.end - s.start) * (k * k * (3 - 2 * k));
		}
		pts.push({ seq: i, v });
	}
	return pts;
}
