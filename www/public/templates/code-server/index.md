# code-server on Servera

VS Code in the browser, with a terminal and a home folder that stays, to write and run code from any machine.

- Category: Developer tools
- License: MIT
- Website: https://coder.com/docs/code-server
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/code-server/compose.yaml

## What it creates

- code-server: on its own domain (`codercom/code-server:4.151.0`)

Generated for it: CODE_SERVER_PASSWORD.

## The first sign-in

The generated PASSWORD, on the sign-in page. It is read at each start, so change the variable and redeploy. There are no accounts: whoever has the password has a shell in the container and reaches the project's private network. Settings, extensions and projects are kept in /home/coder. sudo does not work on Servera, so there is no apt: install the languages and tools you need in the home folder. Port 8080 is code-server's own: the terminal has PORT=8080 set, so start your app on another one (PORT=3000 npm start) and open it at https://<domain>/proxy/3000/. Wrong passwords count for all visitors together, so somebody guessing can keep you out for a while: to prevent that, make the domain Team only. It is a box to develop in, without Docker; to put an app online, use servera up.

## Start it

`servera add -t code-server`, or press + on a Servera dashboard and type code-server.
