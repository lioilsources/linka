<script lang="ts">
	import type { SegmentData } from '../types';
	import { fmtDur } from '../state/selectors';

	let {
		segments,
		agentName,
		highlight = null,
		onpick,
		compact = false,
		follow = true
	}: {
		segments: SegmentData[];
		agentName: string;
		highlight?: number | null;
		onpick?: (s: SegmentData) => void;
		compact?: boolean;
		follow?: boolean;
	} = $props();

	let box: HTMLDivElement | undefined = $state();

	$effect(() => {
		void segments.length;
		if (!box) return;
		if (highlight != null) {
			box.querySelector<HTMLElement>(`[data-seq="${highlight}"]`)?.scrollIntoView({ block: 'center', behavior: 'smooth' });
		} else if (follow) {
			box.scrollTo({ top: box.scrollHeight, behavior: 'smooth' });
		}
	});
</script>

<div class="tx" class:compact bind:this={box} aria-live="polite">
	{#each segments as s, i (s.seq)}
		{@const first = i === 0 || segments[i - 1].speaker !== s.speaker}
		<div class="row {s.speaker}" class:first data-seq={s.seq}>
			{#if first}<div class="who">{s.speaker === 'agent' ? agentName : 'Zákazník'}</div>{/if}
			<button class="bubble" class:hl={highlight === s.seq} disabled={!onpick} onclick={() => onpick?.(s)}>
				<span class="text">{s.text}</span>
				<span class="meta mono">s{s.seq} · {fmtDur(s.t0)}</span>
			</button>
		</div>
	{/each}
</div>

<style>
	.tx {
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		overflow-y: auto;
		min-height: 0;
		height: 100%;
		padding: 0.4rem 0.6rem 1rem 0;
		scrollbar-width: thin;
		scrollbar-color: var(--line-2) transparent;
	}
	.row {
		display: flex;
		flex-direction: column;
		max-width: 80%;
		animation: arrive 320ms var(--ease) both;
	}
	.row.first {
		margin-top: 0.5rem;
	}
	.row.customer {
		align-self: flex-start;
	}
	.row.agent {
		align-self: flex-end;
		align-items: flex-end;
	}
	.who {
		font-size: 0.72rem;
		color: var(--ink-3);
		margin: 0 0.2rem 0.2rem;
	}
	.customer .who {
		color: var(--amber);
	}
	.bubble {
		text-align: left;
		border: 1px solid transparent;
		border-radius: 0.8rem;
		padding: 0.55rem 0.85rem 0.45rem;
		font-size: 1rem;
		line-height: 1.4;
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		color: var(--ink);
	}
	.bubble:disabled {
		cursor: default;
		opacity: 1;
	}
	.customer .bubble {
		background: var(--bg-3);
		border-left: 3px solid var(--amber);
		border-top-left-radius: 0.25rem;
	}
	.agent .bubble {
		background: #2d333b;
		border-top-right-radius: 0.25rem;
	}
	.bubble.hl {
		border-color: var(--teal);
		box-shadow: 0 0 0 3px var(--teal-wash);
	}
	.meta {
		font-size: 0.62rem;
		color: var(--ink-3);
		align-self: flex-end;
	}
	.compact .bubble {
		font-size: 0.82rem;
		padding: 0.4rem 0.65rem 0.3rem;
	}
	.compact .row {
		max-width: 92%;
	}
	@keyframes arrive {
		from {
			opacity: 0;
			transform: translateY(0.6rem);
		}
	}
</style>
