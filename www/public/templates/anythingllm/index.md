# AnythingLLM on Servera

Chat with your documents and run agents on the LLM provider you choose, with a vector database built in.

- Category: AI
- License: MIT
- Website: https://anythingllm.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/anythingllm/compose.yaml

## What it creates

- AnythingLLM: on its own domain (`mintplexlabs/anythingllm:1.21`)

Generated for it: AUTH_TOKEN, JWT_SECRET.

## The first sign-in

The instance password is AUTH_TOKEN; AnythingLLM has no sign-in until it has one, so the template sets it, with JWT_SECRET, and no page is ever open. After signing in, pick an LLM provider (OpenAI, Anthropic, an Ollama it can reach…) and its key on the onboarding page; nothing runs models here, unlike the Open WebUI template, and documents are embedded and stored by AnythingLLM itself. Those settings are kept on the volume. For accounts with usernames, turn on multi-user mode in Settings → Security, which makes the account you enter there the admin and replaces the instance password. Until then, change the password with the AUTH_TOKEN variable: a password changed or turned off in Settings → Security lasts only until the next restart.

## Start it

`servera add -t anythingllm`, or press + on a Servera dashboard and type AnythingLLM.
