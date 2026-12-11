<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import * as echarts from 'echarts/core';
	import { BarChart, LineChart } from 'echarts/charts';
	import { GridComponent, MarkAreaComponent, MarkLineComponent, MarkPointComponent, TooltipComponent } from 'echarts/components';
	import { SVGRenderer } from 'echarts/renderers';
	import type { EChartsCoreOption } from 'echarts/core';

	echarts.use([LineChart, BarChart, GridComponent, TooltipComponent, MarkLineComponent, MarkAreaComponent, MarkPointComponent, SVGRenderer]);

	let { option, label }: { option: EChartsCoreOption; label: string } = $props();
	let el: HTMLDivElement | undefined = $state();
	let chart = $state.raw<echarts.ECharts | null>(null);
	let ro: ResizeObserver | null = null;

	const reduced = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;

	onMount(() => {
		if (!el) return;
		chart = echarts.init(el, null, { renderer: 'svg' });
		ro = new ResizeObserver(() => chart?.resize());
		ro.observe(el);
	});

	$effect(() => {
		const o = option;
		if (!chart) return;
		chart.setOption({ animation: !reduced, animationDuration: 400, animationDurationUpdate: 300, ...o }, { notMerge: false, lazyUpdate: true });
	});

	onDestroy(() => {
		ro?.disconnect();
		chart?.dispose();
	});
</script>

<div class="chart" bind:this={el} role="img" aria-label={label}></div>

<style>
	.chart {
		width: 100%;
		height: 100%;
		min-height: 0;
	}
</style>
