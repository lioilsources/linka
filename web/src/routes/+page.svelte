<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { DirectorApi } from '../lib/api';
	import { App } from '../lib/app.svelte';
	import { provideApp } from '../lib/ctx';
	import type { StepId } from '../lib/state/selectors';
	import Footer from '../lib/ui/Footer.svelte';
	import Header from '../lib/ui/Header.svelte';
	import AskView from '../lib/views/AskView.svelte';
	import BigPictureView from '../lib/views/BigPictureView.svelte';
	import CallView from '../lib/views/CallView.svelte';
	import FlowView from '../lib/views/FlowView.svelte';
	import ReviewView from '../lib/views/ReviewView.svelte';

	const app = new App();
	provideApp(app);

	onMount(() => {
		document.documentElement.classList.add('stage-scale');
		void app.boot(new URL(location.href));
		// Expose for e2e and the presenter's console.
		(window as unknown as { linka: App }).linka = app;
	});
	onDestroy(() => {
		document.documentElement.classList.remove('stage-scale');
		app.destroy();
	});

	function directorKey(): string | null {
		try {
			return localStorage.getItem('linka.directorKey');
		} catch {
			return null;
		}
	}

	function onkey(e: KeyboardEvent) {
		const t = e.target as HTMLElement | null;
		if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)) return;
		if (e.metaKey || e.ctrlKey || e.altKey) return;
		const key = directorKey();
		if (e.key === ' ') {
			e.preventDefault();
			if (app.replay) app.next();
			else if (key) void new DirectorApi(key).beat(1).catch(() => {});
		} else if (e.key === 'ArrowLeft' || e.key === 'Backspace') {
			if (app.replay) app.prev();
			else if (key) void new DirectorApi(key).beat(-1).catch(() => {});
		} else if (e.key === 'r' || e.key === 'R') {
			void app.switchToReplay();
		} else if (e.key === 'p' || e.key === 'P') {
			const rp = app.replay;
			if (rp) {
				if (app.status.playing === false) rp.resume();
				else rp.pause();
			} else app.deck.toggle();
		} else if (/^[1-5]$/.test(e.key)) {
			app.setView(Number(e.key) as StepId);
		}
	}
</script>

<svelte:window onkeydown={onkey} />

<div class="stage">
	<Header />
	<main data-step={app.step}>
		{#if app.error}
			<div class="msg">
				<p>{app.error}</p>
				<p class="faint">Spusťte server, nebo otevřete záznam: <span class="mono">?mode=replay&amp;bundle=/cesta/</span></p>
			</div>
		{:else if !app.ready}
			<div class="msg faint"><p>Načítám…</p></div>
		{:else if app.step === 1}
			<CallView />
		{:else if app.step === 2}
			<AskView />
		{:else if app.step === 3}
			<ReviewView />
		{:else if app.step === 4}
			<FlowView />
		{:else}
			<BigPictureView />
		{/if}
	</main>
	<Footer />
</div>

<style>
	.stage {
		height: 100vh;
		height: 100dvh;
		display: grid;
		grid-template-rows: auto 1fr auto;
		/* minmax(0) keeps long nowrap footer text from widening the page */
		grid-template-columns: minmax(0, 1fr);
		overflow: hidden;
	}
	main {
		min-height: 0;
		position: relative;
	}
	.msg {
		display: grid;
		place-content: center;
		height: 100%;
		text-align: center;
		font-size: 1.2rem;
	}
	.msg p {
		margin: 0.3rem;
	}
</style>
