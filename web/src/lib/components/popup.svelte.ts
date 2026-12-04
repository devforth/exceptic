// A popup fixed under its control (popup.ts): open, placed once shown, closed by Esc, a click
// outside, scrolling or resizing. Built in a component's script, where its effect lives.
import { tick } from 'svelte';
import {
	closeWhenLeft,
	escapeCloses,
	popupPlace,
	type PopupAlign,
	type PopupPlace
} from './popup.ts';

/** The elements of a popup, read when needed: its control, itself, and what counts as inside. */
export type PopupParts = {
	control?: HTMLElement | null;
	popup?: HTMLElement | null;
	inside: (Element | null | undefined)[];
};

export class Popup {
	open = $state(false);
	place: PopupPlace = $state({ top: 0, left: 0, minWidth: 0 });
	#parts: () => PopupParts;
	#align: PopupAlign;

	/** `fixed` false: a popup placed in the page, which scrolling and resizing leave open. */
	constructor(parts: () => PopupParts, options: { align?: PopupAlign; fixed?: boolean } = {}) {
		this.#parts = parts;
		this.#align = options.align ?? 'left';
		const fixed = options.fixed ?? true;

		$effect(() => {
			if (!this.open) return;

			return closeWhenLeft(
				() => this.#parts().inside.map((element) => element ?? undefined),
				(refocus) => this.close(refocus),
				{ fixed }
			);
		});
	}

	/** Opens it and places it once it is drawn and has its size. */
	async show(): Promise<void> {
		this.open = true;
		await tick();

		const { control, popup } = this.#parts();

		if (!control) return;

		this.place = popupPlace(
			control.getBoundingClientRect(),
			{ width: popup?.offsetWidth ?? 0, height: popup?.offsetHeight ?? 0 },
			this.#align
		);
	}

	/** Closes it; refocus gives the focus back to its control. */
	close(refocus: boolean): void {
		this.open = false;

		if (refocus) this.#parts().control?.focus();
	}

	/** Handles Esc while it is open; true when it did. */
	escape(event: KeyboardEvent): boolean {
		return escapeCloses(event, this.open, (refocus) => this.close(refocus));
	}
}
