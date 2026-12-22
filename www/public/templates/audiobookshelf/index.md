# Audiobookshelf on Servera

A server for audiobooks and podcasts, with apps that keep your progress in sync.

- Category: Media
- License: GPL-3.0
- Website: https://www.audiobookshelf.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/audiobookshelf/compose.yaml

## What it creates

- Audiobookshelf: on its own domain (`ghcr.io/advplyr/audiobookshelf:2.39.0`)
- Root user: private (`ghcr.io/advplyr/audiobookshelf:2.39.0`)

Generated for it: AUDIOBOOKSHELF_ROOT_PASSWORD.

## The first sign-in

root with AUDIOBOOKSHELF_ROOT_PASSWORD (the Root user service's variables). Audiobookshelf asks the first visitor to create the root user and no variable sets it, so that one-shot service creates it as soon as Audiobookshelf answers, then exits; it does so on the first deploy only, so change the password in Audiobookshelf afterwards. A template cannot mount host folders, so the libraries live on volumes: add a library on /audiobooks and upload books in the browser, and one on /podcasts for podcasts from their feeds.

## Start it

`servera add -t audiobookshelf`, or press + on a Servera dashboard and type Audiobookshelf.
