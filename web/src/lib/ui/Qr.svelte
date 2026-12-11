<script lang="ts">
	import QRCode from 'qrcode';

	let { url }: { url: string } = $props();
	let svg = $state('');
	$effect(() => {
		QRCode.toString(url, { type: 'svg', margin: 1, color: { dark: '#191c21', light: '#ecebe6' } })
			.then((s) => (svg = s))
			.catch(() => (svg = ''));
	});
</script>

<div class="qr" aria-label="QR kód pro otázky z publika">{@html svg}</div>

<style>
	.qr :global(svg) {
		width: 100%;
		height: auto;
		display: block;
		border-radius: 0.4rem;
	}
</style>
