const ANON_KEY = "cdp_anonymous_id";
const USER_KEY = "cdp_user_id";

function store(): Storage | null {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    // localStorage can throw in privacy modes / sandboxed frames.
    return null;
  }
}

/** Returns the persisted anonymous id, generating and storing one on first use. */
export function anonymousId(): string {
  const s = store();
  let id = s?.getItem(ANON_KEY) ?? null;
  if (!id) {
    id = globalThis.crypto.randomUUID();
    s?.setItem(ANON_KEY, id);
  }
  return id;
}

/** Returns the identified user id, if any. */
export function getUserId(): string | null {
  return store()?.getItem(USER_KEY) ?? null;
}

/** Persists the identified user id. */
export function setUserId(id: string): void {
  store()?.setItem(USER_KEY, id);
}

/** Forgets the identified user id so later events go out anonymously again. */
export function clearUserId(): void {
  store()?.removeItem(USER_KEY);
}
