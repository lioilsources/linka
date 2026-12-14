<script lang="ts">
	import { useApp } from '../ctx';
	import { approvedRunbookIds, stageCall } from '../state/selectors';
	import CustomerCard from '../ui/CustomerCard.svelte';
	import HintCard from '../ui/HintCard.svelte';
	import Review from '../ui/Review.svelte';
	import Transcript from '../ui/Transcript.svelte';
	import Waveform from '../ui/Waveform.svelte';
	import type { SegmentData } from '../types';

	const app = useApp();
	const core = $derived(app.core);
	const call = $derived(stageCall(core));
	const detail = $derived(call ? app.calls[call.id] : undefined);
	const audio = $derived(call?.started.audio ?? null);
	const peaks = $derived(audio ? (app.peaks[audio.peaks] ?? null) : null);
	const audioUrl = $derived(audio ? app.api.audioUrl(audio.mp3) : null);
	const duration = $derived(call?.ended?.duration_s ?? peaks?.duration_s ?? detail?.duration_s ?? 0);

	const elapsed = $derived.by(() => {
		if (!call) return 0;
		// A player blocked by autoplay keeps its start offset; use the scenario clock then.
		if (audioUrl && app.deck.src === audioUrl && !app.deck.blocked && (app.deck.playing || app.deck.time > 0)) return app.deck.time;
		if (call.ended) return call.ended.duration_s;
		const last = call.segments.at(-1)?.t1 ?? 0;
		return Math.max(last, (core.st ?? call.startedSt) - call.startedSt);
	});

	let tab = $state<'tx' | 'review' | 'masked'>('tx');
	let highlight = $state<number | null>(null);
	let lastCall = '';
	$effect(() => {
		if (call && call.id !== lastCall) {
			lastCall = call.id;
			tab = 'tx';
			highlight = null;
		}
	});

	const analysis = $derived(call?.analysis ?? detail?.analysis ?? null);
	const approved = $derived(approvedRunbookIds(core));
	const customerSegs = $derived(call ? call.segments.filter((s) => s.speaker === 'customer').length : 0);

	function seek(t: number) {
		if (!call || !audio) return;
		if (app.replay && !call.ended && app.deck.src === audioUrl) app.deck.seek(t);
		else app.playSegment(call.id, t, null);
	}
	function pick(s: SegmentData) {
		if (call?.ended) app.playSegment(call.id, s.t0, s.t1);
	}
	function evidence(seq: number) {
		tab = 'tx';
		highlight = seq;
		const s = call?.segments.find((x) => x.seq === seq);
		if (s && call) app.playSegment(call.id, s.t0, s.t1);
	}
</script>

{#if !call}
	<div class="empty">
		<p>Zatím žádný hovor.</p>
		<p class="faint">Příběh začne krokem Hovor H1.</p>
	</div>
{:else}
	<div class="seat">
		<CustomerCard {call} state={app.state} {elapsed} />

		<section class="center">
			<div class="wave panel">
				<Waveform {peaks} time={elapsed} {duration} onseek={audio ? seek : undefined} />
			</div>
			{#if call.ended}
				<div class="tabs" role="tablist">
					<button role="tab" aria-selected={tab === 'tx'} class:on={tab === 'tx'} onclick={() => (tab = 'tx')}>Přepis</button>
					<button role="tab" aria-selected={tab === 'review'} class:on={tab === 'review'} onclick={() => (tab = 'review')} disabled={!analysis}
						>Zhodnocení{#if !analysis}<span class="faint"> · počítá se</span>{/if}</button
					>
					<button role="tab" aria-selected={tab === 'masked'} class:on={tab === 'masked'} onclick={() => (tab = 'masked')} disabled={!detail}
						>Maskovaný pohled</button
					>
				</div>
			{/if}
			<div class="body">
				{#if tab === 'review' && analysis}
					<Review {analysis} state={app.state} segments={call.segments} latencyMs={call.analysisLatencyMs} onevidence={evidence} dense />
				{:else if tab === 'masked' && detail}
					<div class="masked">
						<p class="note">Tohle jde do indexu. Osobní údaje nahradily značky, jména i čísla zůstala jen v hovoru.</p>
						<Transcript segments={detail.masked_segments} agentName={call.started.agent.short} follow={false} />
					</div>
				{:else}
					<Transcript segments={call.segments} agentName={call.started.agent.short} {highlight} onpick={call.ended ? pick : undefined} />
				{/if}
			</div>
		</section>

		<aside class="assist">
			<h2 class="panel-title">Nápověda</h2>
			{#each call.hints as h (h.hint_id)}
				<HintCard hint={h} {approved} />
			{:else}
				<div class="none">
					{#if call.ended}
						<p>K tomuhle hovoru žádná nápověda nebyla.</p>
						<p class="faint">Tuhle poruchu dnes ještě nikdo nevyřešil.</p>
					{:else if customerSegs >= 2}
						<p>Zatím nic podobného.</p>
						<p class="faint">Hledám po každé replice zákazníka ve vyřešených hovorech.</p>
					{:else}
						<p class="faint">Čekám, až zákazník popíše problém.</p>
					{/if}
				</div>
			{/each}
		</aside>
	</div>
{/if}

<style>
	.seat {
		display: grid;
		grid-template-columns: 19rem 1fr 25rem;
		gap: 1.4rem;
		height: 100%;
		min-height: 0;
		padding: 1.2rem 1.6rem;
	}
	.center {
		display: flex;
		flex-direction: column;
		gap: 0.8rem;
		min-height: 0;
		min-width: 0;
	}
	.wave {
		height: 6.5rem;
		flex: none;
		padding: 0.6rem 0.9rem 0.6rem 5.6rem;
	}
	.tabs {
		display: flex;
		gap: 0.3rem;
		border-bottom: 1px solid var(--line);
		flex: none;
	}
	.tabs button {
		background: none;
		border: 0;
		border-bottom: 2px solid transparent;
		padding: 0.35rem 0.9rem 0.5rem;
		color: var(--ink-2);
		font-weight: 500;
		font-size: 0.95rem;
	}
	.tabs button.on {
		color: var(--ink);
		border-bottom-color: var(--teal);
	}
	.tabs button:disabled {
		opacity: 0.5;
		cursor: default;
	}
	.body {
		flex: 1;
		min-height: 0;
	}
	.masked {
		display: flex;
		flex-direction: column;
		height: 100%;
		min-height: 0;
	}
	.note {
		margin: 0 0 0.4rem;
		font-size: 0.85rem;
		color: var(--teal-ink);
	}
	.assist {
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
		min-height: 0;
		overflow-y: auto;
		border-left: 1px solid var(--line);
		padding-left: 1.4rem;
	}
	.none p {
		margin: 0 0 0.3rem;
		font-size: 0.95rem;
	}
	.empty {
		display: grid;
		place-content: center;
		height: 100%;
		text-align: center;
		font-size: 1.3rem;
	}
	.empty p {
		margin: 0.2rem;
	}
</style>
