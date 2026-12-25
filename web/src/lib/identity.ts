/** What confirms a risky step: the password, and a current code when two-step sign-in is on. */
export const noIdentity = { password: '', code: '' }

/** What a request that has to be confirmed carries: those, or a passkey's answer in place of both (ADR 0130). */
export type Proof = typeof noIdentity | { passkey: Record<string, unknown> }
