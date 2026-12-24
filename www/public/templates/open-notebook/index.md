# Open Notebook on Servera

A research notebook in the style of NotebookLM that summarizes your sources, chats with them and makes podcasts of them, on the model providers you choose.

- Category: AI
- License: MIT
- Website: https://www.open-notebook.ai
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/open-notebook/compose.yaml

## What it creates

- Open Notebook: on its own domain (`lfnovo/open_notebook:1.16.0`)
- SurrealDB: private (`surrealdb/surrealdb:v2.7.0-dev`)

Generated for it: OPEN_NOTEBOOK_ENCRYPTION_KEY, OPEN_NOTEBOOK_PASSWORD, SURREAL_PASSWORD.

## The first sign-in

No accounts, one password: OPEN_NOTEBOOK_PASSWORD. Then add a provider's API key and choose the default models under Manage → Models; nothing is summarized or answered before. The keys are stored encrypted with OPEN_NOTEBOOK_ENCRYPTION_KEY: with another value they cannot be read, and you enter them again. To change the password, change the variable and deploy, but leave SURREAL_PASSWORD as it is: the database reads it on its first start only.

## Start it

`servera add -t open-notebook`, or press + on a Servera dashboard and type Open Notebook.
