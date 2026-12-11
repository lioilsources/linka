import { getContext, setContext } from 'svelte';
import type { App } from './app.svelte';

const KEY = Symbol('linka-app');

export function provideApp(app: App) {
	setContext(KEY, app);
}

export function useApp(): App {
	return getContext<App>(KEY);
}
