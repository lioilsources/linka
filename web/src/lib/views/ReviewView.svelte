<script lang="ts">
	import { useApp } from '../ctx';
	import { fmtDur, lastEndedCall } from '../state/selectors';
	import Review from '../ui/Review.svelte';

	const app = useApp();
	const call = $derived(lastEndedCall(app.core));
	const detail = $derived(call ? app.calls[call.id] : undefined);
	const analysis = $derived(call?.analysis ?? detail?.analysis ?? null);
	const segments = $derived(call?.segments.length ? call.segments : (detail?.segments ?? []));
	let picked = $state<number | null>(null);
	const turn = $derived(picked == null ? null : (segments.find((s) => s.seq === picked) ?? null));

	$effect(() => {
		if (call && !app.calls[call.id]) void app.loadCall(call.id);
	});

	function evidence(seq: number) {
		picked = seq;
		const s = segments.find((x) => x.seq === seq);
		if (s && call) app.playSegment(call.id, s.t0, s.t1);
	}
</script>

{#if !call || !analysis}
	<div class="empty">
		<p>{call ? 'Model hovor právě vyhodnocuje.' : 'Zhodnocení přijde po konci prvního hovoru.'}</p>
	</div>
{:else}
	<div class="wrap">
		<div class="head">
			<h2>Zhodnocení hovoru</h2>
			<span class="faint">
				Operátor {call.started.agent.name}, zákazník {call.started.customer.name}, <span class="mono">{fmtDur(call.ended?.duration_s)}</span>
			</span>
		</div>
		<div class="main">
			<Review {analysis} state={app.state} {segments} latencyMs={call.analysisLatencyMs} onevidence={evidence} />
		</div>
		<div class="turn" class:on={!!turn} aria-live="polite">
			{#if turn}
				<span class="ref">s{turn.seq}</span>
				<span class="who">{turn.speaker === 'agent' ? call.started.agent.short : 'Zákazník'}</span>
				<span class="text">„{turn.text}“</span>
				<span class="mono faint">{fmtDur(turn.t0)}</span>
			{:else}
				<span class="faint">Klikněte na důkaz u položky a uslyšíte repliku.</span>
			{/if}
		</div>
	</div>
{/if}

<style>
	.wrap {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		height: 100%;
		min-height: 0;
		padding: 1.4rem 1.6rem 1rem;
	}
	.head {
		display: flex;
		align-items: baseline;
		gap: 1.2rem;
	}
	h2 {
		margin: 0;
		font-size: 1.6rem;
		font-weight: 600;
	}
	.main {
		flex: 1;
		min-height: 0;
	}
	.turn {
		display: flex;
		align-items: baseline;
		gap: 0.8rem;
		padding: 0.7rem 1rem;
		border-radius: var(--r-m);
		border: 1px dashed var(--line);
		font-size: 1rem;
		min-height: 3rem;
	}
	.turn.on {
		border: 1px solid var(--line-2);
		background: var(--bg-2);
	}
	.who {
		color: var(--ink-3);
		font-size: 0.85rem;
	}
	.text {
		flex: 1;
		font-size: 1.1rem;
	}
	.empty {
		display: grid;
		place-content: center;
		height: 100%;
		font-size: 1.3rem;
	}
</style>
