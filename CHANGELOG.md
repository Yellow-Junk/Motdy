# Changelog

## Unreleased

### Features

* add five built-in templates (`minimal`, `clean`, `retro`, `cyberpunk`, `sunset`) selectable by name via the `template` config option, `-template` flag or `MOTDY_TEMPLATE` env var

## [0.4.0](https://github.com/Yellow-Junk/Motdy/compare/v0.3.0...v0.4.0) (2026-12-09)


### Features

* add military, monkeypark, fresh and onepiece themes, redesign cyberpunk ([6278423](https://github.com/Yellow-Junk/Motdy/commit/6278423d9dd2c012f5c652c1dc39ed43d73f2701)), closes [#13](https://github.com/Yellow-Junk/Motdy/issues/13)
* brutalist theme ([e000a32](https://github.com/Yellow-Junk/Motdy/commit/e000a3214606fc40f8e984fde62e1a4bd1bc4d2e))
* install and uninstall commands ([e867034](https://github.com/Yellow-Junk/Motdy/commit/e86703438fad52785f3e97dd307e72732e3028b9))
* install and uninstall commands ([225c67e](https://github.com/Yellow-Junk/Motdy/commit/225c67e594e40fdddcf4a66d526d25227ba6cf21)), closes [#18](https://github.com/Yellow-Junk/Motdy/issues/18)
* live mode with background refresh ([0977359](https://github.com/Yellow-Junk/Motdy/commit/097735955c033fd39da540d52e6a96bb77e0d92a))
* live mode with background refresh ([4d67339](https://github.com/Yellow-Junk/Motdy/commit/4d67339a41caf49499e72f54f3d3b4314ceea525)), closes [#16](https://github.com/Yellow-Junk/Motdy/issues/16)
* military, monkeypark, fresh and onepiece themes; redesigned cyberpunk ([0a1ea46](https://github.com/Yellow-Junk/Motdy/commit/0a1ea46ccc8d91ee0c130e20a854280fb3cf5252))
* modular rewrite with native system variables and built-in themes ([c974bdd](https://github.com/Yellow-Junk/Motdy/commit/c974bdd03a5a6f04b866ebd95a9312e29b7fc902))
* modular rewrite with native system variables and built-in themes ([f260896](https://github.com/Yellow-Junk/Motdy/commit/f2608967c24bd79b4803517f324458d54317f846)), closes [#7](https://github.com/Yellow-Junk/Motdy/issues/7)
* reminders that only show when something needs doing ([dbc4a37](https://github.com/Yellow-Junk/Motdy/commit/dbc4a3759592202cfb81990e140c10ca106345c9))
* reminders that only show when something needs doing ([2d5a423](https://github.com/Yellow-Junk/Motdy/commit/2d5a4238496941e1cf6365d65ab2e57b3ad937ad)), closes [#9](https://github.com/Yellow-Junk/Motdy/issues/9)


### Bug Fixes

* address follow-up review findings ([77c42f7](https://github.com/Yellow-Junk/Motdy/commit/77c42f75c210ea1008b73a84db130fff774c1293))
* address live mode review findings ([c7efb62](https://github.com/Yellow-Junk/Motdy/commit/c7efb6234cd095bfad2db15eb91dcd5413fa3fc0))
* address pull request review findings ([1ec7d4a](https://github.com/Yellow-Junk/Motdy/commit/1ec7d4a8dae203be961b6f703dae3f947583aecd))
* address reminder review findings ([88bac8f](https://github.com/Yellow-Junk/Motdy/commit/88bac8f3d96037772294c8c48ffdf223cbb3541d))
* flatpak update check failing under cron ([69efabd](https://github.com/Yellow-Junk/Motdy/commit/69efabdf93a945e9195f671501569a2b0f401793))
* flatpak update check failing under cron ([d378937](https://github.com/Yellow-Junk/Motdy/commit/d37893725af1fe8fe68fca1d3d110e08f10d3910)), closes [#11](https://github.com/Yellow-Junk/Motdy/issues/11)
* keep crontab edits made while a question is open ([c976527](https://github.com/Yellow-Junk/Motdy/commit/c976527d469bdfd055e54f755ff171cb06d98fc0))
* let done rewrite an explicitly named output in live mode ([5f38fdb](https://github.com/Yellow-Junk/Motdy/commit/5f38fdb0e9cad9f4afd9500a6307a49fb2a5961a))
* never remove cron jobs or files motdy cannot prove are its own ([71defc3](https://github.com/Yellow-Junk/Motdy/commit/71defc387268034fb05e296eaff067668c1918c1))
* pass Flatpak location variables to the user service ([3457d64](https://github.com/Yellow-Junk/Motdy/commit/3457d64184043f407fc8d5f0cbee371e8a785c01))
* pass location variables with values for older systemd-run ([a516e1d](https://github.com/Yellow-Junk/Motdy/commit/a516e1d8163292303685d4224fee5d5a51108e68))
* show n/a instead of 0% when usage is unknown ([cf4f747](https://github.com/Yellow-Junk/Motdy/commit/cf4f747b78371a8c8b357a37382ee47ad5c3fa76))
* show update status in the brutalist theme ([eb4cdfe](https://github.com/Yellow-Junk/Motdy/commit/eb4cdfeaf9472a83f9925ca13852f1af7f16f933))

## [0.3.0](https://github.com/Yellow-Junk/Motdy/compare/v0.2.0...v0.3.0) (2026-03-03)


### Features

* change default config and template ([#5](https://github.com/Yellow-Junk/Motdy/issues/5)) ([33e41d2](https://github.com/Yellow-Junk/Motdy/commit/33e41d25845483f8266ae6d929611378adcb806c))

## [0.2.0](https://github.com/Yellow-Junk/Motdy/compare/v0.1.0...v0.2.0) (2026-03-03)


### Features

* add installer ([410333a](https://github.com/Yellow-Junk/Motdy/commit/410333a1f07b3daa62d65cda6616e0fcd88a0bf7))
* add installer ([713c979](https://github.com/Yellow-Junk/Motdy/commit/713c9799fe79641cc418c6fac99724f2598043f2))
* add installer ([1ae24d2](https://github.com/Yellow-Junk/Motdy/commit/1ae24d2ee0e6e24ee27098ed801901dbcbf0c263))
