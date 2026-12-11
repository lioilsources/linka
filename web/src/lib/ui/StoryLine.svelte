<script lang="ts">
	import { STEPS, type StepId } from '../state/selectors';

	let { current, beatStep, onpick }: { current: StepId; beatStep: StepId; onpick: (s: StepId) => void } = $props();
</script>

<!-- The story as a line with five stations: the beat's station is lit amber, the viewed one is ringed. -->
<nav class="line" aria-label="Kroky příběhu">
	<div class="rail" aria-hidden="true"></div>
	{#each STEPS as s (s.id)}
		<button
			class="stop"
			class:here={s.id === beatStep}
			class:viewed={s.id === current}
			class:past={s.id < beatStep}
			aria-current={s.id === current ? 'step' : undefined}
			onclick={() => onpick(s.id)}
		>
			<span class="dot" aria-hidden="true"><span class="n">{s.id}</span></span>
			<span class="label">{s.label}</span>
		</button>
	{/each}
</nav>

<style>
	.line {
		position: relative;
		display: grid;
		grid-template-columns: repeat(5, 1fr);
		align-items: start;
		min-width: 0;
	}
	.rail {
		position: absolute;
		left: 10%;
		right: 10%;
		top: 0.85rem;
		height: 2px;
		background: repeating-linear-gradient(90deg, var(--line-2) 0 6px, transparent 6px 11px);
	}
	.stop {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.3rem;
		background: none;
		border: 0;
		padding: 0 0.3rem;
		color: var(--ink-3);
	}
	.dot {
		width: 1.7rem;
		height: 1.7rem;
		border-radius: 50%;
		background: var(--bg);
		border: 2px solid var(--line-2);
		display: grid;
		place-items: center;
		transition:
			background 200ms var(--ease),
			border-color 200ms var(--ease);
	}
	.n {
		font-family: var(--mono);
		font-size: 0.75rem;
		font-weight: 500;
	}
	.label {
		font-size: 0.8rem;
		white-space: nowrap;
		font-weight: 500;
	}
	.stop:hover .label {
		color: var(--ink);
	}
	.past {
		color: var(--ink-2);
	}
	.past .dot {
		border-color: var(--ink-3);
		background: var(--bg-3);
	}
	.here .dot {
		background: var(--amber);
		border-color: var(--amber);
		color: #2a1a00;
		box-shadow: 0 0 0 0.3rem var(--amber-wash);
	}
	.here {
		color: var(--amber-ink);
	}
	.viewed .label {
		color: var(--ink);
		text-decoration: underline;
		text-decoration-thickness: 2px;
		text-underline-offset: 0.35rem;
		text-decoration-color: var(--ink-3);
	}
	.viewed.here .label {
		text-decoration-color: var(--amber);
	}
	.viewed:not(.here) .dot {
		border-color: var(--ink);
	}
</style>
