<script lang="ts">
	import ThreadReader from '$lib/ThreadReader.svelte';
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();
</script>

<ThreadReader {data} {form} />
