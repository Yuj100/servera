# 0093. The installers open with the mark

- **Status:** Accepted
- **Date:** 2026-12-21
- **Refines:** [0092 The CLI looks like the dashboard](0092-the-cli-looks-like-the-dashboard.md)

## Context

The installer is the first thing a person sees of Servera: a page of `==>` lines and whatever apt,
Docker and the image pulls printed, ending in a block of text. The dashboard opens with the mark as
a field of dithered dots (`MarkField`); the CLI now draws in the dashboard's language (ADR 0092).

## Decision

1. **The mark, in a terminal.** `brand/source/terminal-mark.py` draws the dashboard's field (the
   same 4×4 Bayer dither) in Braille cells, 24×11, and writes it into `scripts/install.sh` and
   `scripts/install-cli.sh` between `# >>> mark` and `# <<< mark`; `terminal-mark.sh` renders the
   mark with headless Chrome first. It is regenerated when the mark changes, never edited by hand.
   It is drawn in the terminal's own ink: the field faint, the mark plain, the band of light bold,
   so it reads on light and dark terminals without asking which.
2. **The server installer** (bash) opens with the mark beside what it is about to do (this server,
   the dashboard and apps addresses, where data goes; for `--join` the installation it joins), and a
   band of light crosses it once. Then one line per step, as the CLI draws them: a spinner while it
   runs, ✓ with how long it took and a detail when done. What the commands print goes to
   `/var/log/servera-install.log` (mode 600); when a step fails the screen shows ✕, the reason, the
   log's last lines and its path. It ends with what to open: the setup link for the owner account,
   then backups and the `.env` copy. An upgrade and a join end with their own line.
3. **The CLI installer** (POSIX sh, run by dash) shows the mark still, with its steps and the next
   command.
4. **Plain when not for a person.** Without a terminal on stdout, with `NO_COLOR` or `TERM=dumb`,
   both print the lines they did before; nothing changes for automation.

## Consequences

- A failure shows what failed and where the rest is, instead of a scroll of package output.
- The installers grow by a few kilobytes of mark data.
- A terminal narrower than 100 columns gets the summary under the mark rather than beside it.
