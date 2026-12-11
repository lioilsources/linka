<script lang="ts">
	import type { AppStateJson, LiveStateData } from '../types';
	import type { LiveCall } from '../state/reducer';
	import { fmtDur, label } from '../state/selectors';

	let { call, state, elapsed }: { call: LiveCall; state: AppStateJson | null; elapsed: number } = $props();
	const c = $derived(call.started.customer);
	const live = $derived<LiveStateData | null>(call.liveStates.at(-1) ?? null);
	const moodWord = (v: number) => (v <= -2 ? 'rozzlobený' : v === -1 ? 'podrážděný' : v === 0 ? 'neutrální' : v === 1 ? 'spokojený' : 'nadšený');
</script>

<aside class="card">
	<div class="who">
		<div class="call-id mono">{call.id}{#if call.started.hero}<span class="hero">{call.started.hero}</span>{/if}</div>
		<h2>{c.name}</h2>
		<div class="mono faint">č. {c.customer_no}</div>
	</div>

	<dl>
		<dt>Kraj</dt>
		<dd>{label(state?.taxonomy.regions, c.region)}</dd>
		<dt>Tarif</dt>
		<dd>{label(state?.taxonomy.tariffs, c.tariff)}</dd>
		{#if c.device}
			<dt>Zařízení</dt>
			<dd class="dev">{c.device}{#if c.firmware}<span class="fw mono">FW {c.firmware}</span>{/if}</dd>
		{/if}
	</dl>

	<div class="agent">
		<span class="faint">Na lince</span>
		<strong>{call.started.agent.name}</strong>
	</div>

	<div class="timer" class:on={!call.ended}>
		<span class="mono">{fmtDur(call.ended ? call.ended.duration_s : elapsed)}</span>
		<span class="state">{call.ended ? 'Hovor skončil' : 'Probíhá hovor'}</span>
	</div>

	{#if live}
		<div class="ai" aria-live="polite">
			<div class="ai-k">Model průběžně</div>
			<div class="chip">{label(state?.taxonomy.topics, live.topic)}</div>
			<div class="sig">{live.issue_signature}</div>
			<div class="mood">Nálada: <strong>{moodWord(live.sentiment)}</strong></div>
		</div>
	{/if}
</aside>

<style>
	.card {
		display: flex;
		flex-direction: column;
		gap: 1.2rem;
		padding: 1.3rem 1.3rem;
		min-height: 0;
	}
	.call-id {
		font-size: 0.75rem;
		color: var(--ink-3);
		display: flex;
		gap: 0.5rem;
		align-items: center;
	}
	.hero {
		color: var(--amber-ink);
		border: 1px solid var(--amber);
		border-radius: 0.25rem;
		padding: 0 0.3rem;
	}
	h2 {
		margin: 0.25rem 0 0.1rem;
		font-size: 1.6rem;
		font-weight: 600;
		letter-spacing: -0.01em;
		line-height: 1.15;
	}
	dl {
		display: grid;
		grid-template-columns: auto 1fr;
		gap: 0.45rem 1rem;
		margin: 0;
		font-size: 0.9rem;
	}
	dt {
		color: var(--ink-3);
	}
	dd {
		margin: 0;
	}
	.dev {
		font-weight: 600;
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		align-items: baseline;
	}
	.fw {
		font-weight: 400;
		font-size: 0.8rem;
		color: var(--ink-2);
	}
	.agent {
		display: flex;
		flex-direction: column;
		font-size: 0.9rem;
		border-top: 1px solid var(--line);
		padding-top: 1rem;
	}
	.timer {
		display: flex;
		align-items: baseline;
		gap: 0.8rem;
	}
	.timer .mono {
		font-size: 2.2rem;
		font-weight: 500;
		color: var(--ink-2);
	}
	.timer.on .mono {
		color: var(--amber-ink);
	}
	.state {
		font-size: 0.8rem;
		color: var(--ink-3);
	}
	.ai {
		margin-top: auto;
		border-left: 3px solid var(--teal);
		padding: 0.2rem 0 0.2rem 0.8rem;
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		font-size: 0.85rem;
	}
	.ai-k {
		color: var(--teal-ink);
		font-size: 0.75rem;
	}
	.chip {
		align-self: flex-start;
		background: var(--teal-wash);
		color: var(--teal-ink);
		border-radius: 0.3rem;
		padding: 0.1rem 0.5rem;
		font-weight: 500;
	}
	.sig {
		color: var(--ink);
	}
	.mood {
		color: var(--ink-2);
	}
</style>
