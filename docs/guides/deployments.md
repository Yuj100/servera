# Deployments

A service's **Deployments** lists everything that was deployed, newest first: the commit's subject,
the image, or the note its changes were deployed with ([changes](changes.md)). Where the code is the
one that ran before, it is called by what it changed, such as `Port 9999` or `GREETING added`. A
[function](functions.md) has no commit, so it is what changed in its files, such as `index.ts +3
−1`. The live one has a green dot, one on its way says what it is doing and for how long, or what it
waits for, and one that failed says why, in red until a newer one is live; one that was [held
back](first-visitor.md) says it in amber. Where the same commit or image was deployed by several
people, or in several ways, its rows also say by whom.

## One deployment

Press a row to open it:

- **How it is**: Building, Deploying, Live, or what went wrong. Under it, for a failure, what the app
  printed last and a button to the setting that mends it, such as **Raise Memory** or **Edit
  Variables**.
- **Its steps** and how long each took: Build (Pull for an image), Pre-Deploy when the service has
  such a command, Start until the containers run, Check until they pass their
  [health check](health-checks.md). A press on a step goes to its part of the log.
- **Its log**, from the clone or pull to the last line, with a red bar beside errors. It follows new
  lines and stops while you read further up. `/` searches it; the ⋯ menu downloads it.

**Settings Used…** in the ⋯ menu lists the settings it ran with, and what they are today where that
differs.

## Again, or back

What the ⋯ menu offers depends on the deployment:

| In the ⋯ menu | Code or image | Settings and variables |
| --- | --- | --- |
| **Redeploy**, for the live one and one that failed | this deployment's | today's |
| **Put This One Back**, for one that was live before | this deployment's | as they were |
| **Deploy Latest Commit**, where a push does not deploy by itself | the newest of the branch | today's |

**Put This One Back** takes the service back whole: its settings and its own variables are the saved
ones again, so the next deploy does not undo it. Changes that wait for a deploy are lost, so it asks
first when there are any. Shared variables and those of other services stay as they are. The new
deployment is called **Put back:** and the name of the one it brings back. A newer image is under
the service's Settings → Source ([images](images.md)).

**Cancel** stops one that is on its way; the one that is live stays. **Stop…**, in the menu of the
service's Overview, takes the live one offline until the service is started again.
