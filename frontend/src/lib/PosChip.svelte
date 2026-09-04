<script lang="ts">
	import MorphologyChip from '$lib/MorphologyChip.svelte';

	let { pos }: { pos: string } = $props();
</script>

<MorphologyChip category="pos" code={pos} />
