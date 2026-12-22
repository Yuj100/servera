# Trilium Notes on Servera

A hierarchical note-taking app for a personal knowledge base, with rich text, code and canvas notes, scripting and desktop sync.

- Category: Productivity
- License: AGPL-3.0
- Website: https://triliumnotes.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/trilium/compose.yaml

## What it creates

- Trilium Notes: on its own domain (`triliumnext/trilium:v0.108.1`)

Generated for it: TRILIUM_PASSWORD.

## The first sign-in

Trilium has one user and no account: sign in with TRILIUM_PASSWORD. Trilium asks whoever opens it first to create the document and set its password, and no variable does either, so the template does both before Trilium answers on its domain (with Trilium's demo notes, which you can delete), and those pages are never open. The variable is read on the first deploy only, so change the password in Trilium afterwards, under Options → Password. To sync the Trilium desktop app, choose "sync with a server" when it first starts and give it this service's URL and the same password.

## Start it

`servera add -t trilium`, or press + on a Servera dashboard and type Trilium Notes.
