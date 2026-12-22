# The iPhone and Mac apps

The Servera app for iPhone, iPad and Mac ([servera-build/ios](https://github.com/servera-build/ios))
shows your projects and how their services are doing; on the Mac it does what the dashboard does.

## Install

- **iPhone and iPad**: the Servera app, in beta on TestFlight until version 1.0 is on the App Store.
- **Mac** (macOS 26 or later): download
  [Servera.dmg](https://github.com/servera-build/ios/releases/latest/download/Servera.dmg), open it
  and drag Servera to Applications. It is notarized by Apple, and updates itself: **Servera → Check
  for Updates…** checks at once.

## Pair an app

1. On the dashboard, open **Account** and, under **Apps**, choose **Connect an App**.
2. On an iPhone, scan the code with the camera, or open the app and choose **Scan Code**. On a Mac,
   choose **Open on This Mac**, or **Copy Link** and paste it in the app on the Mac you want to pair.
3. The app shows the installation's address. Connect only to an installation you signed in to and
   asked for a code.

The code works once and for two minutes. The dialog closes by itself when the app is paired.

Each app gets a device token of its own, with your access. It is not one of your
[API tokens](api-tokens.md) and does not show among them.

## Settings that ask for your password

Your password, two-step sign-in, backups and their recovery key, sign-in providers and pairing
another app ask for your password first, and a code when two-step sign-in is on. The app may then
change them for ten minutes; another app, or a script's API token, may not
([ADR 0079](../adr/0079-paired-apps-confirm-the-password.md)). An account that signs in only through
an identity provider has no password to confirm, and makes these changes in the dashboard.

## Unpair

Choose **Unpair** next to the app under **Account → Apps**, or **Unpair** in the app's account
menu. Either signs the app out at once.

## Approve a CLI sign-in

`servera login` shows a code. In the app, **Settings → CLI Sign-in** for the installation, type it:
the app shows the machine's name, its address and when it asked, and approves with Face ID or the
passcode. As in the dashboard, the code is typed, never followed from a link, so a code someone
sends you is a reason to stop. The token the CLI receives expires no later than the phone's own.

## Notifications

In the app, open **Settings → Phone notifications** and turn **Notifications** on. iOS asks for
permission the first time. The phone then receives what you choose there: by default every event
that is critical or a warning (a crash, a failed deploy or backup, a takeover, a triggered monitor),
and, if you administer the installation, a server going offline, a disk filling up or failing.
**Send** under *Send a test* checks the whole way.

A question that [waits for your yes](ask-first.md) always comes, whatever you chose: one notification at a
time, however many an agent asks.

Each phone sets its own notifications, for each installation it is paired with. A phone receives a
project's events only while you are a member of its workspace; removing you, or unpairing the
phone, stops them at once. **Account → Apps** on the dashboard says which phones have them on.

### How they travel

Apple delivers notifications only for the app's publisher, so they go through a small relay the
project runs at `relay.servera.build` ([servera-build/push](https://github.com/servera-build/push)). The relay never sees
what a notification says:

- When you turn notifications on, the phone makes a key for this installation and gives it the
  public half; the private half never leaves the phone.
- The installation seals each notification to that key. The relay and Apple carry only the sealed
  bytes and a placeholder, "New notification", which the app replaces with the real text on the
  phone.
- The relay holds, per phone and installation, Apple's token for the phone and a grant that lets
  the installation reach it. Unpairing drops the grant.

The installation sends to the relay over HTTPS, so it needs to reach `relay.servera.build` on
port 443. If it cannot,
or the relay is down, everything else works and notifications do not arrive; the dashboard's other
[channels](alerts.md) (e-mail, Slack, Telegram, webhooks) are unaffected. The design is
[ADR 0077](../adr/0077-phone-notifications.md).

## Reaching the installation

The phone talks to the installation's own address, as the dashboard does, so it needs to reach it:
over the internet, or on a VPN such as Tailscale for a private installation. Nothing about your
projects goes through any other server; notifications go through the relay sealed, as above.
