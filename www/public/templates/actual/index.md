# Actual Budget on Servera

Personal budgeting with envelope budgets, synced across your devices.

- Category: Finance
- License: MIT
- Website: https://actualbudget.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/actual/compose.yaml

## What it creates

- Actual Budget: on its own domain (`actualbudget/actual-server:26.12.0`)

Generated for it: nothing.

## The first sign-in

Whoever opens it first sets the server password, and it cannot be set from a variable: open its domain and set yours right after deploying. If someone got there first, reset it with servera ssh -s "Actual Budget" -- node /app/scripts/reset-password.js and check its budgets.

## Start it

`servera add -t actual`, or press + on a Servera dashboard and type Actual Budget.
