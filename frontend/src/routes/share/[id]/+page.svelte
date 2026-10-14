<script lang="ts">
	import ThreadReader from '$lib/ThreadReader.svelte';
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();
</script>

<svelte:head>
	<meta name="robots" content="noindex, nofollow" />
</svelte:head>

<ThreadReader data={data.reader} {form} />
