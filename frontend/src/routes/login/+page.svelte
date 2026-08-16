<main>
	<div class="card">
		<h1>Language Tutor</h1>
		<p>Sign in to save texts and track your progress.</p>
		<a href="/auth/google" class="btn-primary">Continue with Google</a>
	</div>
</main>

<style>
	main {
		display: flex;
		align-items: center;
		justify-content: center;
		min-height: 100vh;
		padding: 2rem;
	}

	.card {
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 0.5rem;
		padding: 2rem;
		width: 100%;
		max-width: 320px;
		display: flex;
		flex-direction: column;
		gap: 1rem;
		text-align: center;
	}

	h1 {
		font-family: var(--font-display);
		font-size: 1.25rem;
		margin: 0;
		color: var(--main-color);
	}

	p {
		margin: 0;
		font-size: 0.875rem;
		color: var(--sub-color);
	}

	.btn-primary {
		display: inline-block;
		padding: 0.75rem 1rem;
		border-radius: 0.375rem;
		background: var(--main-color);
		color: var(--bg-color);
		font-weight: 600;
		text-decoration: none;
	}

	.btn-primary:hover {
		opacity: 0.85;
	}
</style>
