import type { Envelope, Mode } from '../types';

/** Receives events from a source. `reset` = drop state (new run or replay rebuild). */
export interface EventSink {
	reset(run: number, mode: Mode): void;
	apply(events: Envelope[]): void;
	/** Connection / playback status for the UI. */
	status?(s: SourceStatus): void;
}

export interface SourceStatus {
	connected: boolean;
	/** Replay only. */
	beatIndex?: number;
	beatCount?: number;
	playing?: boolean;
	waiting?: 'next' | 'approval' | null;
	ended?: boolean;
	error?: string | null;
}

export interface EventSource {
	readonly mode: Mode;
	start(sink: EventSink): void;
	stop(): void;
}
