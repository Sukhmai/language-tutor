<script lang="ts">
	import { moodLabel, numberLabel, personLabel, posLabel, tenseLabel } from '$lib/wordLabels';

	export type MorphologyCategory = 'pos' | 'tense' | 'mood' | 'person' | 'number';

	let { category, code }: { category: MorphologyCategory; code: string } = $props();

	const labelFor = {
		pos: posLabel,
		tense: tenseLabel,
		mood: moodLabel,
		person: personLabel,
		number: numberLabel
	} satisfies Record<MorphologyCategory, (code: string) => string>;

	const label = $derived(labelFor[category](code));
</script>

<span class="chip" class:pos={category === 'pos'} class:tense={category === 'tense'} class:mood={category === 'mood'} class:person={category === 'person'} class:number={category === 'number'}>{label}</span>

<style>
	.chip {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.02em;
		padding: 0.1rem 0.4rem;
		border-radius: 999px;
		background: color-mix(in srgb, var(--chip-color) 18%, transparent);
		color: var(--chip-color);
		border: 1px solid color-mix(in srgb, var(--chip-color) 45%, transparent);
		white-space: nowrap;
	}

	.pos { --chip-color: var(--label-pos); }
	.tense { --chip-color: var(--label-tense); }
	.mood { --chip-color: var(--label-mood); }
	.person { --chip-color: var(--label-person); }
	.number { --chip-color: var(--label-number); }
</style>
