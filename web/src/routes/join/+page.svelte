<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { AnswerState } from '../../lib/answer.svelte';
	import { App } from '../../lib/app.svelte';
	import { lastEndedCall, stageCall } from '../../lib/state/selectors';
	import AnswerText from '../../lib/ui/AnswerText.svelte';
	import Transcript from '../../lib/ui/Transcript.svelte';

	// Audience page (plan §8.3): live transcript, one question per 5 s, own answer.
	const MAX_LEN = 300;
	const COOLDOWN_MS = 5000;
	const MAX_PER_SESSION = 20;

	const app = new App(true);
	let room = $state('');
	let session = '';
	let text = $state('');
	let sent = $state(0);
	let lastAt = $state(0);
	let now = $state(Date.now());
	let err = $state<string | null>(null);
	const ans = new AnswerState();
	let tick: ReturnType<typeof setInterval> | undefined;

	const live = $derived(stageCall(app.core));
	const target = $derived(live && !live.ended ? live : lastEndedCall(app.core));
	const wait = $derived(Math.max(0, COOLDOWN_MS - (now - lastAt)));

	onMount(() => {
		const u = new URL(location.href);
		room = u.searchParams.get('room') ?? '';
		session = sessionStorage.getItem('linka.session') ?? crypto.randomUUID();
		sessionStorage.setItem('linka.session', session);
		void app.boot(new URL('/?mode=live', location.href));
		tick = setInterval(() => (now = Date.now()), 500);
	});
	onDestroy(() => {
		clearInterval(tick);
		app.destroy();
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		const q = text.trim();
		if (!q || wait > 0 || sent >= MAX_PER_SESSION || !target) return;
		err = null;
		lastAt = Date.now();
		try {
			const res = await fetch('/api/join/ask', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ room, session, text: q })
			});
			if (!res.ok) {
				const body = (await res.json().catch(() => ({}))) as { error?: string };
				throw new Error(body.error ?? `HTTP ${res.status}`);
			}
			sent++;
			text = '';
			const callId = target.id;
			void ans.run(q, (h, s) => app.api.ask(callId, q, 'call', h, s));
		} catch (e2) {
			err = e2 instanceof Error ? e2.message : String(e2);
		}
	}
</script>

<svelte:head><title>Linka · otázka z publika</title></svelte:head>

<div class="join">
	<header>
		<div class="brand">Linka</div>
		<div class="faint">{app.state?.brand ?? ''}, syntetická data</div>
	</header>

	{#if app.error}
		<p class="faint">Demo teď neběží. Zkuste to za chvíli.</p>
	{:else if !target}
		<p class="faint">Čekáme na první hovor.</p>
	{:else}
		<section class="tx">
			<div class="k">{target.ended ? 'Hovor skončil' : 'Právě probíhá hovor'}</div>
			<Transcript segments={target.segments} agentName={target.started.agent.short} compact />
		</section>

		<form onsubmit={submit}>
			<textarea bind:value={text} maxlength={MAX_LEN} rows="3" placeholder="Na co se chcete hovoru zeptat?" aria-label="Otázka"></textarea>
			<div class="row">
				<span class="faint mono">{text.length}/{MAX_LEN}</span>
				<button class="btn primary" disabled={!text.trim() || wait > 0 || sent >= MAX_PER_SESSION}>
					{wait > 0 ? `Za ${Math.ceil(wait / 1000)} s` : 'Zeptat se'}
				</button>
			</div>
			{#if sent >= MAX_PER_SESSION}<p class="faint">Vyčerpali jste otázky pro tuto relaci.</p>{/if}
			{#if err}<p class="err">{err}</p>{/if}
		</form>

		{#if ans.question}
			<section class="ans" aria-live="polite">
				<div class="k">{ans.question}</div>
				{#if ans.error}<p class="err">{ans.error}</p>{:else}<AnswerText text={ans.text} citations={ans.citations} busy={ans.busy} />{/if}
				<p class="faint small">Moderátor může otázku ukázat na plátně.</p>
			</section>
		{/if}
	{/if}
</div>

<style>
	.join {
		max-width: 34rem;
		margin: 0 auto;
		padding: 1rem;
		display: flex;
		flex-direction: column;
		gap: 1rem;
		min-height: 100dvh;
		font-size: 0.85rem;
	}
	.brand {
		font-size: 1.3rem;
		font-weight: 600;
		color: var(--amber-ink);
	}
	.k {
		font-size: 0.75rem;
		color: var(--ink-3);
		margin-bottom: 0.3rem;
	}
	.tx {
		height: 45dvh;
		display: flex;
		flex-direction: column;
	}
	textarea {
		width: 100%;
		background: var(--bg-2);
		border: 1px solid var(--line-2);
		border-radius: var(--r-m);
		padding: 0.6rem 0.8rem;
		resize: none;
	}
	.row {
		display: flex;
		justify-content: space-between;
		align-items: center;
		margin-top: 0.4rem;
	}
	.ans {
		border-left: 3px solid var(--teal);
		padding-left: 0.8rem;
		font-size: 1rem;
	}
	.err {
		color: var(--amber-ink);
	}
	.small {
		font-size: 0.7rem;
	}
</style>
