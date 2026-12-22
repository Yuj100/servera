# Navidrome on Servera

Music server that streams your own collection to the browser and to Subsonic-compatible apps.

- Category: Media
- License: GPL-3.0
- Website: https://www.navidrome.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/navidrome/compose.yaml

## What it creates

- Navidrome: on its own domain (`navidrome/navidrome:0.65.0`)

Generated for it: NAVIDROME_ADMIN_PASSWORD.

## The first sign-in

admin (NAVIDROME_ADMIN_USER) with NAVIDROME_ADMIN_PASSWORD. Navidrome asks the first visitor to create its admin and no variable does it, so the first start creates that admin before Navidrome answers on its domain; it does so on the first deploy only, so change the password in Navidrome afterwards, not in the variables. A template cannot mount host folders, so the music lives on the /music volume: copy a folder in with tar -cf - -C ~/Music . \| servera ssh -s Navidrome -- tar -xf - -C /music. Navidrome watches the folder and picks new files up by itself. Add people under Settings → Users, and point Subsonic-compatible apps at this service's domain.

## Start it

`servera add -t navidrome`, or press + on a Servera dashboard and type Navidrome.
