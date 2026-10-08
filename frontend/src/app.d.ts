// See https://svelte.dev/docs/kit/types#app.d.ts
// for information about these interfaces
declare global {
	namespace App {
		// interface Error {}
		interface Locals {
			/**
			 * The signed-in (or guest) user. Empty exactly when `anonymous` is
			 * true: hooks.server.ts only lets a cookieless request through
			 * without creating a user on the routes in lib/server/visitor.ts,
			 * and mintToken refuses an empty id, so any route not written for
			 * anonymous visitors fails loudly rather than acting as nobody.
			 */
			userId: string;
			hasAccount: boolean;
			/** True for a cookieless visitor who has not acted yet. */
			anonymous: boolean;
		}
		// interface PageData {}
		// interface PageState {}
		// interface Platform {}
	}
}

export {};
