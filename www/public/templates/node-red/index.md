# Node-RED on Servera

Low-code automation that wires devices, APIs and online services together as flows in the browser.

- Category: Automation
- License: Apache-2.0
- Website: https://nodered.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/node-red/compose.yaml

## What it creates

- Node-RED: on its own domain (`nodered/node-red:5`)

Generated for it: NODE_RED_ADMIN_PASSWORD, NODE_RED_CREDENTIAL_SECRET.

## The first sign-in

admin (NODE_RED_ADMIN_USER) with NODE_RED_ADMIN_PASSWORD. Node-RED's editor is open to anyone by default, and a flow can run code on the server, so the first start writes /data/settings.js with a sign-in before the editor answers. The password is read at each start: change the variable and redeploy. NODE_RED_CREDENTIAL_SECRET encrypts the credentials your flows keep, so do not change it once flows have credentials. The endpoints your flows publish with HTTP In nodes stay public; protect them with httpNodeAuth in /data/settings.js (servera ssh -s Node-RED). Nodes installed from the palette are kept on the volume.

## Start it

`servera add -t node-red`, or press + on a Servera dashboard and type Node-RED.
