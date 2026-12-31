## Unreleased

- The selects for recipients and campaigns use the component of the Studio. A missing required entry is explained at the field.

## 2026.12.0

First stable version, together with Core and Studio 2026.12.0, which it needs.

- [Versions](https://github.com/TonkaGo/TonkaGoCore/blob/main/docs/versions.md) now name the year and the month of a release. In `go.mod` this version is `v1.202612.0`.

## v1.0.0-rc.2

- Built and tested with Core v1.0.0-rc.9 and Studio v1.0.0-rc.2.
- The manifest declares the lowest core and studio version the bundle needs (`min_core`, `min_studio`); the core warns when the installed version is older.

## v1.0.0-rc.1

Release candidate for 1.0, built and tested with Core v1.0.0-rc.1. No changes to the behaviour since the previous version.

## v0.3.0-beta.1

Built and tested with Core v0.3.0-beta.1. Core, Skeleton and all bundles share this version number. No changes to the behaviour since the previous version.

## v0.2.0-beta.1

Uses the published TonkaGoCore Go module without local path replacements.
Update Core and installed bundles together and test with `GOWORK=off`.

## v0.2.0-beta.2

Added [lifecycle events](docs/events.md).

## v0.2.0-beta.5

- Newsletter previews and the campaign status use the Studio translations.
- The public confirmation and unsubscribe pages fall back to English when the browser asks for none of the five languages.

## v0.2.0-beta.6

- All messages of the campaign, queue and settings pages appear in the Studio language. Some were always German.

## v0.2.0-beta.7

Cancelling a campaign works again inside Studio. Its frame blocks the dialogs of the browser, so the button did nothing before.

## v0.2.0-beta.8

The pages use the slim tab bar of the Studio editors. Tab names appear on hover, and every tab has its own link. Overview, Recipients, Campaigns, Queue and Delivery are now tabs. Needs the Studio of Skeleton v0.2.0-beta.30 or later.
