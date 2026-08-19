<script lang="ts">
	import TextProgress from '$lib/TextProgress.svelte';

	let { textId, initialContent }: { textId: string; initialContent: string } = $props();

</script>

<TextProgress {textId} {initialContent} compact />
