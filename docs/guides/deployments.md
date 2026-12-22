# Deployments

A service's **Deployments** lists everything that was deployed, newest first: the commit's subject,
the image, or the note its changes were deployed with ([changes](changes.md)). A
[function](functions.md) has no commit, so it is what changed in its files, such as
`index.ts +3 −1`. The live one has a green dot, one on its way says what it is doing and for how long,
and one that failed says why. Where the same commit or image was deployed by several people, or in
several ways, its rows also say by whom.

## One deployment

Press a row to open it:

- **How it is**: Building, Deploying, Live, or what went wrong. Under it, for a failure, what the app
  printed last and a button to the setting that mends it, such as **Raise Its Memory** or **Edit
  Variables**.
- **Its steps** and how long each took: Build (Pull for an image), Pre-Deploy when the service has
  such a command, Start until the containers run, Check until they pass their
  [health check](health-checks.md). A press on a step goes to its part of the log.
- **Its log**, from the clone or pull to the last line, with a red bar beside errors. It follows new
  lines and stops while you read further up. `/` searches it; the ⋯ menu downloads it.

**Its Settings…** in the ⋯ menu lists the settings it ran with, and what they are today where that
differs.

## Again, or back

| In the ⋯ menu | Code or image | Settings |
| --- | --- | --- |
| **Deploy Latest Commit** (or **Image**) | the newest of the branch or tag | today's |
| **Redeploy** | this deployment's | today's |
| **Put This One Back** | this deployment's | as they were |
| **Redeploy as It Was**, for one that never went live | this deployment's | as they were |

Variables are always today's. Where the settings have not changed since, two of these would do the
same, and only one is there.

**Cancel** stops one that is on its way; the one that is live stays. **Stop…** takes the live one
offline until the service is started again.
