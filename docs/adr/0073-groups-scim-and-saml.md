# 0073. Groups, SCIM and SAML

- **Status:** Accepted; an administrator can be deactivated through SCIM since [0128](0128-administrators-of-the-installation.md)
- **Date:** 2026-12-16

## Context

ADR 0065 lets people sign in through an OpenID Connect provider or GitHub, and join workspaces by
invitation or by e-mail domain. Organizations that run an identity provider expect three more
things before they put a team on Servera, and 1.0 asks for them:

- **who belongs where comes from the provider's groups**, not from invitations kept by hand;
- **leaving the company ends access at once**, not at the next day's sign-in (SCIM);
- **SAML 2.0**, which many providers (ADFS, older Okta and OneLogin setups, Shibboleth) use
  instead of OpenID Connect.

## Decision

### Group mapping

1. A provider may name the claim (OpenID) or attribute (SAML) that carries a person's groups
   (`groups` by default) and **map groups to workspaces and roles**: `engineering → Acme, member`.
   A role is viewer, member or admin; owners are made by people, never by a provider.
2. **At each sign-in, the mapped workspaces follow the groups.** A mapped group the person is in
   gives the workspace with the highest role of their groups; a workspace that a provider's mapping
   gave and no group gives any longer is left. A membership made by an invitation or by hand is not
   the provider's: it is never changed or removed by a mapping.
3. **Require a mapped group** turns a provider into a gate: someone in none of its mapped groups
   cannot sign in through it.
4. A person new to Servera with a mapped group gets an account, as an invitation would give them.

### SCIM 2.0

5. A provider can have a **SCIM token**, made by an administrator and shown once, stored as a hash.
   With it the provider calls `/scim/v2/<provider>/Users` and `/Groups`, the two resources that
   matter: create, read, replace, patch, deactivate.
6. **Deactivating a user disables the account** (`users.disabled_at`): its sessions end, its API
   tokens stop working, and it cannot sign in by any means until it is active again. Deleting a
   user through SCIM deactivates it too: who deployed what stays in the audit log.
7. **SCIM groups feed the same mapping** as sign-in groups, applied as soon as the provider sends a
   change, so a person removed from a group loses the workspace at once.

### SAML 2.0

8. A provider of kind `saml` is described by the identity provider's metadata (a URL, fetched when
   saved, or the XML). Servera is the service provider, with one entity ID (its metadata's address)
   and one assertion consumer URL for the installation, so the dialog shows them before the
   provider is saved; which provider answers is the trip's, bound to the browser.
9. **Assertions must be signed**, for Servera's own request (`InResponseTo`), within their validity
   window and for Servera's audience; the person is the NameID, with the address from the e-mail
   attribute. Unsolicited (IdP-initiated) sign-ins are refused: they cannot be bound to a browser.
10. The trip is bound to the browser as OpenID's is, with a state cookie; the identity provider
   posts back from another site, so over HTTPS that cookie is `SameSite=None; Secure`
   (and `__Host-`, as every cookie that signs somebody in).

Everything else follows ADR 0065 and ADR 0072: a provider session lasts a day, an account with
two-step sign-in or an administrator's is connected only by its owner, and provider settings are
changed from the dashboard only.

## Alternatives considered

- **Groups as workspaces, created on the fly**: a provider's group names are not workspaces, and
  an organization usually has far more groups than teams on Servera. Mapping is explicit.
- **Hard-deleting users on SCIM delete**: the audit trail and the authorship of deployments would
  lose their person. A disabled account keeps them.
- **SAML with IdP-initiated sign-in**: convenient from an app portal, but a response that no request
  of this browser asked for is how SAML login CSRF and replay work. The portal can link to the
  provider's button on Servera's sign-in page instead.
