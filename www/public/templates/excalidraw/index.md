# Excalidraw on Servera

Virtual whiteboard for hand-drawn-like diagrams; drawings stay in your browser and live collaboration uses Excalidraw's room server.

- Category: Productivity
- License: MIT
- Website: https://excalidraw.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/excalidraw/compose.yaml

## What it creates

- Excalidraw: on its own domain (`excalidraw/excalidraw:latest`)

Generated for it: nothing.

## The first sign-in

No sign-in: drawings stay in your browser, and nothing is stored on the server. Live collaboration uses Excalidraw's own room server.

## Start it

`servera add -t excalidraw`, or press + on a Servera dashboard and type Excalidraw.
