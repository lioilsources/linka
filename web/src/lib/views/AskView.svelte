<script lang="ts">
	import { BundleApi, type Scope } from '../api';
	import { AnswerState } from '../answer.svelte';
	import { useApp } from '../ctx';
	import { fmtMs, lastEndedCall } from '../state/selectors';
	import type { Citation } from '../types';
	import AnswerText from '../ui/AnswerText.svelte';
	import Qr from '../ui/Qr.svelte';
	import Transcript from '../ui/Transcript.svelte';

	const app = useApp();
	const call = $derived(lastEndedCall(app.core));
	const detail = $derived(call ? app.calls[call.id] : undefined);
	const segments = $derived(call?.segments.length ? call.segments : (detail?.segments ?? []));

	let scope = $state<Scope>('call');
	let free = $state('');
	let highlight = $state<number | null>(null);
	let cachedAll = $state<string[]>([]);
	const ans = new AnswerState();

	$effect(() => {
		if (call && !app.calls[call.id]) void app.loadCall(call.id);
	});
	$effect(() => {
		const api = app.api;
		if (api instanceof BundleApi) void api.loadQa().then(() => (cachedAll = api.cachedQuestions('all:-:')));
	});
	let lastId = '';
	$effect(() => {
		if (call && call.id !== lastId) {
			lastId = call.id;
			ans.clear();
			highlight = null;
		}
	});

	const questions = $derived(scope === 'call' ? (detail?.questions ?? []) : app.api.freeQuestions ? (detail?.questions ?? []) : cachedAll);
	const audience = $derived(app.core.questions.filter((q) => q.status === 'shown'));
	const canFree = $derived(app.api.freeQuestions);

	function ask(q: string) {
		if (!call || !q.trim()) return;
		highlight = null;
		void ans.run(q, (h, signal) => app.api.ask(call.id, q.trim(), scope, h, signal));
	}

	function onref(c: Citation | null, ref: string) {
		if (!call) return;
		if (ref.startsWith('s')) {
			const seq = Number(ref.slice(1));
			const target = c?.call ?? call.id;
			const seg = (target === call.id ? segments : (app.calls[target]?.segments ?? [])).find((s) => s.seq === seq);
			if (target === call.id) highlight = seq;
			app.playSegment(target, seg?.t0 ?? c?.t0 ?? 0, seg?.t1 ?? null);
		} else if (c?.kind === 'call' && c.call) {
			app.playSegment(c.call, 0, null);
		}
	}
</script>

{#if !call}
	<div class="empty"><p>Na otázky si počkejte, až skončí první hovor.</p></div>
{:else}
	<div class="ask">
		<section class="left">
			<div class="head">
				<h2>Zeptejte se hovoru <span class="faint mono">{call.id}</span></h2>
				<div class="scope" role="radiogroup" aria-label="Rozsah">
					<button role="radio" aria-checked={scope === 'call'} class:on={scope === 'call'} onclick={() => (scope = 'call')}>tento hovor</button>
					<button role="radio" aria-checked={scope === 'all'} class:on={scope === 'all'} onclick={() => (scope = 'all')}>všechny hovory</button>
				</div>
			</div>

			<div class="chips">
				{#each questions as q (q)}
					<button class="chip" class:active={ans.question === q} onclick={() => ask(q)}>{q}</button>
				{/each}
				{#each audience as q (q.qid)}
					<button class="chip aud" onclick={() => canFree && ask(q.text)} disabled={!canFree}>
						<span class="from">Z publika</span>{q.text}
					</button>
				{/each}
			</div>

			<form
				class="free"
				onsubmit={(e) => {
					e.preventDefault();
					ask(free);
				}}
			>
				<input
					bind:value={free}
					maxlength="300"
					disabled={!canFree}
					placeholder={canFree ? 'Vlastní otázka k hovoru…' : 'Vlastní otázka: dostupné v živém režimu'}
					aria-label="Vlastní otázka"
				/>
				<button class="btn primary" disabled={!canFree || !free.trim() || ans.busy}>Zeptat se</button>
			</form>

			<div class="answer" aria-live="polite">
				{#if ans.question}
					<div class="q">{ans.question}</div>
					{#if ans.error}
						<p class="err">{ans.error}</p>
					{:else}
						<div class="a"><AnswerText text={ans.text} citations={ans.citations} busy={ans.busy} {onref} /></div>
					{/if}
					{#if ans.done}
						<div class="stats mono faint">
							první token {fmtMs(ans.done.ttft_ms)} · celkem {fmtMs(ans.done.ms)}{#if ans.done.tokens_out} · {ans.done.tokens_out} tokenů{/if}
						</div>
					{/if}
				{:else}
					<p class="faint idle">Vyberte otázku. Odpověď vzniká jen z přepisu a každé tvrzení odkazuje na repliku.</p>
				{/if}
			</div>
		</section>

		<aside class="right">
			{#if app.state?.config.join_url}
				<div class="join">
					<div class="qrbox"><Qr url={app.state.config.join_url} /></div>
					<p>Zeptejte se z telefonu.</p>
				</div>
			{/if}
			<div class="k">Přepis</div>
			<div class="txwrap">
				<Transcript {segments} agentName={call.started.agent.short} {highlight} compact follow={false} onpick={(s) => app.playSegment(call.id, s.t0, s.t1)} />
			</div>
		</aside>
	</div>
{/if}

<style>
	.ask {
		display: grid;
		grid-template-columns: 1fr 30rem;
		gap: 2rem;
		height: 100%;
		min-height: 0;
		padding: 1.4rem 1.6rem;
	}
	.left {
		display: flex;
		flex-direction: column;
		gap: 1.1rem;
		min-height: 0;
	}
	.head {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
	}
	h2 {
		margin: 0;
		font-size: 1.6rem;
		font-weight: 600;
		letter-spacing: -0.01em;
	}
	h2 .mono {
		font-size: 0.9rem;
		font-weight: 400;
	}
	.scope {
		display: inline-flex;
		border: 1px solid var(--line-2);
		border-radius: 2rem;
		padding: 0.15rem;
	}
	.scope button {
		background: none;
		border: 0;
		padding: 0.3rem 0.9rem;
		border-radius: 2rem;
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	.scope button.on {
		background: var(--bg-3);
		color: var(--ink);
	}
	.chips {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.6rem;
	}
	.chip {
		text-align: left;
		background: var(--bg-2);
		border: 1px solid var(--line);
		border-radius: var(--r-m);
		padding: 0.75rem 1rem;
		font-size: 1.05rem;
		font-weight: 500;
		transition: border-color 120ms;
	}
	.chip:hover:not(:disabled) {
		border-color: var(--teal);
	}
	.chip.active {
		border-color: var(--teal);
		background: var(--teal-wash);
	}
	.chip.aud {
		border-style: dashed;
		border-color: var(--amber);
	}
	.from {
		display: block;
		font-size: 0.7rem;
		color: var(--amber-ink);
		font-weight: 500;
	}
	.free {
		display: flex;
		gap: 0.6rem;
	}
	.free input {
		flex: 1;
		background: var(--bg);
		border: 1px solid var(--line-2);
		border-radius: var(--r-s);
		padding: 0.5rem 0.8rem;
		font-size: 0.95rem;
	}
	.free input:disabled {
		color: var(--ink-3);
		border-style: dashed;
	}
	.answer {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		border-top: 1px solid var(--line);
		padding-top: 1rem;
	}
	.q {
		color: var(--ink-2);
		font-size: 0.95rem;
		margin-bottom: 0.6rem;
	}
	.a {
		font-size: 1.55rem;
		line-height: 1.45;
		max-width: 38em;
		border-left: 3px solid var(--teal);
		padding-left: 1rem;
	}
	.stats {
		margin-top: 0.8rem;
		font-size: 0.7rem;
	}
	.idle {
		font-size: 1rem;
		max-width: 32em;
	}
	.err {
		color: var(--amber-ink);
	}
	.right {
		display: flex;
		flex-direction: column;
		min-height: 0;
		gap: 0.5rem;
		border-left: 1px solid var(--line);
		padding-left: 1.4rem;
	}
	.k {
		font-size: 0.8rem;
		color: var(--ink-3);
	}
	.txwrap {
		flex: 1;
		min-height: 0;
	}
	.join {
		display: flex;
		gap: 1rem;
		align-items: center;
		margin-bottom: 0.6rem;
	}
	.qrbox {
		width: 7rem;
	}
	.empty {
		display: grid;
		place-content: center;
		height: 100%;
		font-size: 1.3rem;
	}
</style>
