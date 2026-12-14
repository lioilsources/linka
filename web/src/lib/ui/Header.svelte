<script lang="ts">
	import { useApp } from '../ctx';
	import { benchCallsPerHour, fmtClock, fmtNum, stepForBeat } from '../state/selectors';
	import StoryLine from './StoryLine.svelte';

	const app = useApp();
	const core = $derived(app.core);
	const gpu = $derived(core.gpu);
	const live = $derived(app.mode === 'live');
	// The demo itself barely loads the GPU, so the header shows measured capacity; live utilisation stays in the tooltip.
	const cph = $derived(benchCallsPerHour(app.state));
</script>

<header class="top">
	<div class="brand">
		<svg viewBox="0 0 32 20" aria-hidden="true"
			><path d="M1 12h8l3-9 5 15 4-9h10" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" /></svg
		>
		<div>
			<div class="name">Linka</div>
			<div class="sub">{app.state?.brand ?? ''}</div>
		</div>
	</div>

	<StoryLine current={app.step} beatStep={stepForBeat(core.beat)} onpick={(s) => app.setView(s)} />

	<div class="meta">
		{#if app.deck.blocked}
			<button class="btn live sound" onclick={() => app.deck.unlock()}>Zapnout zvuk</button>
		{/if}
		<div class="mode" class:live data-testid="mode-badge">
			<span class="pip" aria-hidden="true"></span>{live ? 'ŽIVĚ' : 'ZÁZNAM'}
		</div>
		<div class="clock" title="Čas scénáře">
			<span class="mono">{fmtClock(core.st)}</span>
			{#if core.speed > 1.5}<span class="speed mono">{fmtNum(core.speed)}×</span>{/if}
		</div>
		<div class="gpu" title={`Celý hovor včetně přepisu řeči na jedné kartě L40S, změřeno v benchmarku. Vytížení teď: ${gpu ? fmtNum(gpu.util) + ' %' : '—'}`}>
			<span class="k">Jedna karta</span>
			<span class="mono v">{cph ? `${fmtNum(cph)} hovorů/h` : gpu ? `${fmtNum(gpu.util)} %` : '—'}</span>
		</div>
	</div>
</header>

<style>
	.top {
		display: grid;
		grid-template-columns: 13rem 1fr auto;
		align-items: center;
		gap: 2rem;
		padding: 0.9rem 1.6rem 0.7rem;
		border-bottom: 1px solid var(--line);
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 0.7rem;
		color: var(--amber);
	}
	.brand svg {
		width: 2.2rem;
		height: 1.4rem;
	}
	.name {
		font-size: 1.35rem;
		font-weight: 600;
		color: var(--ink);
		letter-spacing: -0.01em;
		line-height: 1.1;
	}
	.sub {
		font-size: 0.75rem;
		color: var(--ink-3);
	}
	.meta {
		display: flex;
		align-items: center;
		gap: 1.4rem;
	}
	.mode {
		display: inline-flex;
		align-items: center;
		gap: 0.5rem;
		font-weight: 600;
		font-size: 0.85rem;
		letter-spacing: 0.06em;
		padding: 0.3rem 0.75rem;
		border-radius: 2rem;
		border: 1px solid var(--line-2);
		color: var(--ink-2);
	}
	.mode .pip {
		width: 0.55rem;
		height: 0.55rem;
		border-radius: 50%;
		background: var(--ink-3);
	}
	.mode.live {
		border-color: var(--amber);
		color: var(--amber-ink);
		background: var(--amber-wash);
	}
	.mode.live .pip {
		background: var(--amber);
		animation: breathe 2.4s ease-in-out infinite;
	}
	@keyframes breathe {
		50% {
			opacity: 0.35;
		}
	}
	.clock {
		font-size: 1.35rem;
		font-weight: 500;
		display: flex;
		align-items: baseline;
		gap: 0.4rem;
	}
	.speed {
		font-size: 0.75rem;
		color: var(--amber-ink);
	}
	.gpu {
		display: grid;
		grid-template-columns: auto auto;
		align-items: center;
		gap: 0.5rem;
		font-size: 0.8rem;
	}
	.gpu .k {
		color: var(--ink-3);
	}
	.v {
		text-align: right;
	}
	.sound {
		font-size: 0.8rem;
	}
</style>
