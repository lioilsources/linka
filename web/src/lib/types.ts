// Types mirror linka/contracts (events.md, api.md, analysis.schema.json), contract v1.

export type Speaker = 'agent' | 'customer';
export type Mode = 'live' | 'replay';
export type BeatKind = 'fast' | 'realtime' | 'static';
export type StageName = 'asr' | 'analysis' | 'mask' | 'index' | 'cluster' | 'runbook';

export interface Envelope<T = unknown> {
	id: number;
	run: number;
	ts: string;
	st: number;
	beat: string;
	type: string;
	call?: string;
	data: T;
	/** Only in cassettes: ms since recording start. */
	wall_ms?: number;
}

export interface CassetteHeader {
	kind: 'cassette';
	version: number;
	run: number;
	created: string;
}

export interface AgentRef {
	id: string;
	name: string;
	short: string;
}

export interface Customer {
	name: string;
	customer_no: string;
	region: string;
	device: string | null;
	firmware: string | null;
	tariff: string | null;
}

export interface AudioRef {
	mp3: string;
	peaks: string;
}

// ---- event payloads ----

export interface StoryBeatData {
	index: number;
	id: string;
	title: string;
	kind?: BeatKind;
	mode: Mode;
	call?: string;
}

export interface ClockTickData {
	st: number;
	speed: number;
}

export interface CallStartedData {
	agent: AgentRef;
	customer: Customer;
	hero: string | null;
	audio?: AudioRef | null;
	topic_hint?: string | null;
}

export interface SegmentData {
	seq: number;
	speaker: Speaker;
	t0: number;
	t1: number;
	text: string;
	asr_ms?: number;
}

export interface HintData {
	hint_id: string;
	solution_id: string;
	source: 'call' | 'runbook' | 'kb';
	verified: boolean;
	title: string;
	steps: string[];
	source_call: string | null;
	agent_name: string | null;
	age_s: number | null;
	score: number;
	replaces?: string | null;
	ms?: number;
}

export interface LiveStateData {
	topic: string;
	issue_signature: string;
	sentiment: number;
}

export interface CallEndedData {
	duration_s: number;
}

export interface PipelineStageData {
	stage: StageName;
	status: 'start' | 'done';
	ms: number;
	tokens_in: number;
	tokens_out: number;
}

export type QaItemId = 'greeting' | 'identity_check' | 'empathy' | 'clear_steps' | 'recap' | 'closing';
export type ResolutionType = 'fixed_on_call' | 'escalated' | 'callback' | 'unresolved' | 'info_only';
export type PiiType = 'name' | 'phone' | 'customer_no' | 'birth_date' | 'address' | 'email';

export interface Analysis {
	summary: string;
	topic: string;
	issue_signature: string;
	symptoms: string[];
	products: string[];
	device: string | null;
	firmware: string | null;
	resolved: boolean;
	resolution_type: ResolutionType;
	resolution_steps: string[];
	root_cause: string | null;
	sentiment: { start: number; end: number; turning_point_seq: number | null };
	qa: { item: QaItemId; pass: boolean; evidence_seq: number | null }[];
	next_action: string;
	crm_note: string;
	followup_sms: string | null;
	pii: { seq: number; type: PiiType; text: string }[];
}

export interface CallAnalyzedData {
	analysis: Analysis;
	latency_ms: number;
}

export interface RagIndexedData {
	chunks: number;
	solution_id: string | null;
	ms_from_call_end: number;
}

export interface CallCompletedData {
	topic: string;
	cluster_id: string | null;
	resolved: boolean;
	aht_s: number;
	region: string | null;
	device: string | null;
	firmware: string | null;
	sentiment_end: number;
	incident: 'A' | 'B' | null;
	phase: 'pre_fix' | 'post_hint' | 'post_runbook' | null;
	source: 'live' | 'batch';
	st_end: number;
}

export interface ClusterData {
	cluster_id: string;
	label: string;
	count: number;
	resolved_count: number;
	status: 'known' | 'emerging';
}

export interface IncidentData {
	incident_id: string;
	cluster_id: string;
	title: string;
	explanation: string;
	affected: {
		device: string | null;
		firmware: string | null;
		regions: string[];
		device_share?: number;
		firmware_share?: number;
	};
	first_seen_st: number;
	count: number;
}

export interface RunbookStep {
	text: string;
	sources: string[];
}

export interface RunbookDraftedData {
	runbook_id: string;
	version: number;
	cluster_id: string;
	title: string;
	applies_when: string[];
	steps: RunbookStep[];
	verify: string;
	escalate_when: string;
	customer_message: string;
}

export interface RunbookApprovedData {
	runbook_id: string;
	version?: number;
	by: string;
}

export interface GpuSampleData {
	util: number;
	mem_used_gb: number;
	mem_total_gb?: number;
	power_w: number;
}

export interface AudienceQuestionData {
	qid: string;
	text: string;
	session: string;
	status?: 'queued' | 'shown' | 'answered';
}

export interface BotDeflectedData {
	cluster_id: string;
	count?: number;
}

export interface MetricsSnapshotData {
	processed_live: number;
	processed_batch: number;
	index_p50_ms: number;
	index_p95_ms: number;
	hint_p50_ms: number;
}

/** Map of event type → payload; unknown types are ignored by the reducer. */
export interface EventMap {
	'story.beat': StoryBeatData;
	'clock.tick': ClockTickData;
	'call.started': CallStartedData;
	'transcript.segment': SegmentData;
	'assist.hint': HintData;
	'call.live_state': LiveStateData;
	'call.ended': CallEndedData;
	'pipeline.stage': PipelineStageData;
	'call.analyzed': CallAnalyzedData;
	'rag.indexed': RagIndexedData;
	'call.completed': CallCompletedData;
	'cluster.updated': ClusterData;
	'incident.detected': IncidentData;
	'runbook.drafted': RunbookDraftedData;
	'runbook.approved': RunbookApprovedData;
	'gpu.sample': GpuSampleData;
	'audience.question': AudienceQuestionData;
	'bot.deflected': BotDeflectedData;
	'metrics.snapshot': MetricsSnapshotData;
}

export type KnownType = keyof EventMap;

// ---- HTTP API shapes (api.md) ----

export interface BeatDef {
	index: number;
	id: string;
	title: string;
	kind: BeatKind;
	st_from: number;
	st_to?: number | null;
	wall_s?: number | null;
	call: string | null;
	note?: string | null;
}

export interface Taxonomy {
	topics: { id: string; label: string; share?: number; aht_median_s?: number; issues?: { key: string; label: string }[] }[];
	qa_items: { id: string; label: string }[];
	regions: { id: string; label: string; weight?: number }[];
	devices: { id: string; label: string; kind?: string }[];
	tariffs: { id: string; label: string }[];
	incidents?: { key: string; topic: string; label: string }[];
}

export interface Baseline {
	bucket_s: number;
	buckets: { st: number; p10: number; p50: number; p90: number }[];
	topic_share: Record<string, number>;
	aht_s: Record<string, number>;
	incident_aht_model_s?: Partial<Record<'pre_fix' | 'post_hint' | 'post_runbook', number>>;
}

export interface AppStateJson {
	tenant: string;
	run: number;
	mode: Mode;
	brand: string;
	day: string;
	beats: BeatDef[];
	taxonomy: Taxonomy;
	agents: { id: string; name: string; short: string; team?: string }[];
	baseline: Baseline;
	measured: {
		bench: Record<string, unknown> | null;
		hints_eval: Record<string, unknown> | null;
		seed_eval: Record<string, unknown> | null;
	};
	config: {
		gpu_price_czk_per_hour: number | null;
		tau_show?: number;
		join_url?: string | null;
		live_questions?: boolean;
		[k: string]: unknown;
	};
	attribution: string[];
	current_beat?: number | null;
}

export interface CallDetail {
	id: string;
	hero: string | null;
	agent: AgentRef;
	customer: Customer;
	t_start: number;
	duration_s: number;
	source: 'live' | 'batch';
	audio: AudioRef | null;
	segments: SegmentData[];
	masked_segments: SegmentData[];
	analysis: Analysis | null;
	analysis_latency_ms?: number | null;
	questions: string[];
	cluster_id: string | null;
	solution_id: string | null;
}

export interface Citation {
	ref: string;
	kind: 'segment' | 'call' | 'runbook' | 'kb';
	call?: string;
	seq?: number;
	t0?: number;
	title?: string;
	verified?: boolean;
}

export interface AnswerDone {
	answer: string;
	ms: number;
	ttft_ms?: number;
	tokens_out?: number;
}

export interface QaCacheEntry {
	tokens: { t_ms: number; text: string }[];
	citations: { items: Citation[] };
	done: AnswerDone;
}

export type QaCache = Record<string, QaCacheEntry>;

export interface Peaks {
	rate: number;
	duration_s: number;
	agent: number[];
	customer: number[];
}

export interface Health {
	llm: string;
	asr: string;
	embed: string;
	db: string;
	gpu: string;
	detail?: Record<string, unknown>;
}
