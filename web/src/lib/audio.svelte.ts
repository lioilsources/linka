import type { AudioClock } from './source/replay';
import type { AudioRef } from './types';

/**
 * One audio element for the stage. Drives the replay clock in realtime beats
 * and plays snippets for citation chips.
 */
export class AudioDeck implements AudioClock {
	el: HTMLAudioElement | null = null;
	/** URL currently loaded. */
	src = $state<string | null>(null);
	/** Seconds, updated every frame while playing. */
	time = $state(0);
	playing = $state(false);
	/** Autoplay was blocked by the browser; the UI offers a button. */
	blocked = $state(false);
	/** Snippet end (citation playback). */
	private stopAt: number | null = null;
	private raf = 0;

	constructor(private resolve: (path: string) => string = (p) => p) {}

	private ensure(): HTMLAudioElement | null {
		if (typeof window === 'undefined') return null;
		if (!this.el) {
			const a = new Audio();
			a.preload = 'auto';
			a.addEventListener('play', () => {
				this.playing = true;
				this.loop();
			});
			a.addEventListener('pause', () => (this.playing = false));
			a.addEventListener('ended', () => (this.playing = false));
			a.addEventListener('seeked', () => (this.time = a.currentTime));
			this.el = a;
		}
		return this.el;
	}

	setResolver(fn: (path: string) => string) {
		this.resolve = fn;
	}

	private loop = () => {
		cancelAnimationFrame(this.raf);
		const step = () => {
			const a = this.el;
			if (!a) return;
			this.time = a.currentTime;
			if (this.stopAt !== null && a.currentTime >= this.stopAt) {
				a.pause();
				this.stopAt = null;
			}
			if (!a.paused) this.raf = requestAnimationFrame(step);
		};
		this.raf = requestAnimationFrame(step);
	};

	private load(path: string): HTMLAudioElement | null {
		const a = this.ensure();
		if (!a) return null;
		const url = this.resolve(path);
		if (this.src !== url) {
			a.src = url;
			this.src = url;
			this.time = 0;
		}
		return a;
	}

	async start(audio: AudioRef, offsetS: number): Promise<boolean> {
		const a = this.load(audio.mp3);
		if (!a) return false;
		this.stopAt = null;
		try {
			if (a.readyState < 1) {
				await new Promise<void>((res, rej) => {
					const ok = () => (cleanup(), res());
					const bad = () => (cleanup(), rej(new Error('audio load failed')));
					const cleanup = () => {
						a.removeEventListener('loadedmetadata', ok);
						a.removeEventListener('error', bad);
					};
					a.addEventListener('loadedmetadata', ok);
					a.addEventListener('error', bad);
				});
			}
			a.currentTime = offsetS;
			await a.play();
			this.blocked = false;
			return true;
		} catch {
			this.blocked = true;
			return false;
		}
	}

	/** Play one segment of a call (citation chip). */
	async snippet(path: string, t0: number, t1: number | null) {
		const a = this.load(path);
		if (!a) return;
		a.currentTime = Math.max(0, t0 - 0.2);
		this.stopAt = t1 != null ? t1 + 0.3 : null;
		try {
			await a.play();
			this.blocked = false;
		} catch {
			this.blocked = true;
		}
	}

	seek(t: number) {
		if (this.el) {
			this.el.currentTime = t;
			this.time = t;
		}
	}

	// AudioClock
	position(): number | null {
		return this.el && this.src ? this.el.currentTime : null;
	}
	ended() {
		return !!this.el?.ended;
	}
	paused() {
		return !this.el || this.el.paused;
	}
	pause() {
		this.el?.pause();
	}
	resume() {
		void this.el?.play().catch(() => (this.blocked = true));
	}
	toggle() {
		if (!this.el) return;
		if (this.el.paused) this.resume();
		else this.pause();
	}
	stop() {
		this.stopAt = null;
		this.el?.pause();
	}
	/** Retry after a user gesture. */
	unlock() {
		void this.el
			?.play()
			.then(() => (this.blocked = false))
			.catch(() => (this.blocked = true));
	}
}
