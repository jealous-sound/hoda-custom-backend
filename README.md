# Heroes of Dragon Age backend

A Go server, standard library only, for the native client in `../hoda-custom-client`. It owns what a player must not
be able to edit locally: the profile, the economy, the clock, and battle outcomes, which it decides by replaying the
client's simulation. Production runs on Railway at `https://api.hodareborn.com`.

## Run

With both repositories side by side:

```sh
./scripts/play-local.sh
```

The script builds both projects, starts the server on `127.0.0.1:8787`, runs the game, and stops the server when the
game exits; `make run` in the client does the same. The game still asks Local Game or Online Game, and Online Game
plays on this server. Server logs go to `runtime/server.log`.

Online Game keeps its account in `runtime/client-account.dat`, never in the client's own `account.dat`. On the first
run against an empty `runtime` the script creates that account as a copy of the client's `player_save.dat`, so it
starts with the local game's progress. Logging out in the game leaves the next run at the log-in choice. Deleting
`runtime` starts over.

| Variable | Default | |
| --- | --- | --- |
| `HOD_CLIENT_DIR` | `../hoda-custom-client` | client checkout |
| `HOD_BACKEND_ADDR` | `127.0.0.1:8787` | listen address |
| `HOD_BACKEND_DATA` | `runtime` | data directory |
| `HOD_PLAYER_ID` | unset | plays online as this id without an account, such as `local`, importing the client's `player_save.dat` on first start |
| `HOD_ACCOUNT_PATH` | `runtime/client-account.dat` | the game's account file for Online Game |
| `HOD_CLIENT_EXECUTABLE` | the macOS app's binary | the built game, relative to the client checkout |

`make test` runs `go vet` and `go test`. `make run` starts the server alone, and `make format-check` checks `gofmt`.

## Flags

| Flag | Default | |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8787` | listen address |
| `-data` | `runtime` | accounts, profiles, `guilds.json`, `guild_boss_weeks/`, `reports.jsonl`, `maintenance.json`, `activity.json`, `play.json`, `ladder_week.json` |
| `-seed-profile`, `-seed-player` | unset, `local` | imports a client save for one player |
| `-open-unregistered` | off | lets players without an account, such as a seeded `local`, open sessions |
| `-session-idle` | `24h` | unused session tokens expire after this |
| `-guest-idle`, `-prune-every` | `336h`, `1h` | deletes guests that never named themselves or finished the tutorial; `0` keeps them |
| `-trust-cf-connecting-ip` | off | takes the visitor address from `CF-Connecting-IP`; only behind Railway's edge |
| `-min-client-version` | empty | sends `426 Upgrade Required` to older clients |
| `-client-releases`, `-client-releases-every` | the latest client release's `client-update.json`, `1m` | source of `latest` in `/v1/client`; the same signed file the client installs from, served outside GitHub's API rate limit |
| `-client-download-url` | `https://hodareborn.com/#download` | the page the client opens to update |
| `-web-origins` | `https://hodareborn.com` | comma-separated origins whose pages may call `/v1/` from a browser; empty turns CORS off |

## Deploy

Railway builds the `Dockerfile` (see `railway.json`, health check `/healthz`). The server listens on `$PORT`, keeps its
data in `/data`, and runs with `-trust-cf-connecting-ip`. The Railway variable `HOD_MIN_CLIENT_VERSION` feeds
`-min-client-version`. Raise it only for a client release that older clients cannot play alongside, such as a change
to the simulation or to an action's shape.

The browser build of the client calls `/v1/` from `-web-origins`. Every `/v1/` response to an allowed `Origin` carries
`Access-Control-Allow-Origin` and exposes `X-Profile-Revision`. A preflight is answered `204` for `GET`, `POST` and
`PUT` with `Authorization`, `Content-Type`, `If-Match` and `X-Hod-Client`, cached for two hours, and counted as the
`preflight` route.
Other origins get no CORS headers, and `/admin` and `/healthz` never do. Browsers can't set `User-Agent`, so the `426`
gate doesn't see their version; the client refuses Online by itself when `/v1/client` says it is below `minimum`.

## Storage

Each profile is one file in `players/`, replaced whole through a temporary file, so a reader always gets a complete
save. Writes to a profile wait only for other writes to the same profile; reading a profile, the ladders and the admin
directory never wait for a write. No write holds two players at once: a PvP attack lands on its defender after the
attacker's own write is done.

`guilds.json` holds every guild, Onslaught and the world chat, and every guild change rewrites it whole. Opening the
guild and polling its chat only note when a member was last seen and how far they have read. Those notes stay in
memory and reach the file with the next guild change, once a minute, and when the server stops, so a crash loses at
most a minute of them. Notices handed to a player and an idle leader's guild passing to another member are saved at
once.

The guild boss keeps each of its last six weeks in `guild_boss_weeks/<week>.json`, apart from `guilds.json`. Only a
boss hit or a boss claim rewrites a week, and only its own; other guild changes never copy or save boss records. A
server that finds `boss_weeks` in an older `guilds.json` moves them into that folder when it starts. A week already in
the folder wins over the copy.

## Maintenance

Announce a restart before a deploy that players would feel, such as a raised minimum version:

```sh
HOD_ADMIN_TOKEN=... ./scripts/schedule-maintenance.sh 30m
```

The argument is a wait (`30m`, `2h`) or a UTC time (`2026-01-02T15:04:05Z`); `cancel` withdraws it and no argument
shows it. The script calls `PUT`, `DELETE` and `GET /admin/maintenance` on `HOD_SERVER_URL`, production by default.
Those routes need `Authorization: Bearer $HOD_ADMIN_TOKEN` and answer `404` while the server runs without the
variable, which must be at least 32 characters.

Clients read the time from `/v1/client` and count down to it. From 3 minutes before until 10 minutes after,
`battle_start` and `pvp_match` are refused with `422 maintenance`; a battle already under way still finishes. The
schedule is kept in `maintenance.json`, so it survives a deploy made before the announced time. It ends with the first
start after that time, or 10 minutes after it if the server never restarted. Set it from the script, not from a
Railway variable: a variable only applies after a redeploy, which is itself a restart.

## Accounts

A new player is a guest: the client keeps a player id and a device key in `account.dat`, and that file is the only way
back into the account. From the profile screen a guest can pick a login and a password, and from then on signs in on
any device with them. Every sign-in gives that device its own key, so logging one device out leaves the others
playing. Besides the device it was created on, an account keeps its 8 latest sign-ins; one more drops the oldest.

A login is 3 to 24 characters of `A-Z a-z 0-9 . _ -`, starts with a letter or digit, is unique whatever its case, and
cannot be changed. A password is 8 to 64 characters and is stored as a salted PBKDF2-HMAC-SHA256 hash of 600,000
iterations. Changing it signs out every other device. Deleting the account removes the account, the profile, the
guild membership and the player's online record and play time; a leader's guild passes to its most senior member and
closes when nobody is left. Accounts with a login are never pruned as abandoned guests.

A device that is already signed in never sends the password again: it reopens sessions with its own key, so sign-in
limits only touch a new device. `/v1/logins` allows each address 10 tries, one more every 30 seconds, and the whole
server 60, one more a second. Each login also allows 10 tries, one more a minute, shared by every address its owner
has not played from, so guesses spread over many addresses stay slow. A network where one of the account's devices
opened a session, signed in, chose the login or changed the password since the server started skips that per-login
count, so strangers guessing a login cannot lock its owner out from home. The server remembers the 8 latest such
networks per account, in memory only, and forgets them when the password is changed or reset or the account deleted.

Every per-address limit counts an IPv6 /64 as one address and an IPv4-mapped IPv6 address as its IPv4; logs keep the
full address. At most half the server's CPUs hash or check passwords at once. When all of them are busy, sign-in and
the account routes answer `503` with `Retry-After: 1` at once instead of queueing, and the client shows that it could
not reach the server.

There is no self-service recovery. For a player who forgot the password:

```sh
HOD_ADMIN_TOKEN=... ./scripts/reset-password.sh <login>
```

It calls `PUT /admin/logins/{login}/password`, prints `{"player_id", "login", "password"}` with a temporary password
to pass on, and signs out every device of that account. The player logs in with it and changes it in the profile.

Two more token routes settle a PvP event by hand. Both keep the player's revision, so a client that is playing keeps
uploading, and both are logged.

- `POST /admin/players/{id}/events/{cycle}/void` sets that player's banners in the event to 0 and closes its claim.
  Players below move up a place when they claim; prizes already claimed stay paid. It answers `{"player_id", "cycle",
  "banners", "was_claimed", "running"}` with the banners it took away.
- `POST /admin/players/{id}/grants` with `{"reason", "gold", "gems", "prizes"}`, the prizes written as in the PvP
  reward tables, pays them as an event claim would and answers what it granted. It needs a reason and room in the
  roster for any heroes.

`POST /admin/players/{id}/removal` with `{"reason"}` deletes a player outright, as their own account deletion would:
profile, account and device keys, guild place, open sessions, online record and play time. It answers
`{"player_id", "removed": true}`, logs the reason, and drops them from both ladders on their next read. Use it for
accounts built from forged saves.
`POST /admin/players/{id}/reset` with `{"reason"}` keeps the account, its login and guild place but starts the save
over: the server merges the stored save as a new player's first upload, so level, currencies, heroes beyond the
starters, gear, runes, campaign, Nexus, PvP and the running event go back to the start while the name, squads and
settings stay. Look-alike keys are dropped first. The tutorial rewards, scripted packs, free packs already opened, paid
ladder week and battle checks are kept so nothing pays twice. It moves the revision, so a client holding the old one
is refused and reloads, and answers `{"player_id", "revision"}`.

## Monitoring

The same token opens read-only routes that an operator's dashboard polls. They answer JSON, change nothing, and are
neither logged nor counted as traffic while they succeed. A wrong token spends from a per-address allowance of 10
guesses, one back every 30 seconds; the right token is never limited, even from an address that has used up its
guesses, such as a shared outbound address.

| Path | |
| --- | --- |
| `/admin/overview` | who is online and on which client version and platform, today's totals, player and guild counts, players and play time per platform, gems in wallets and Vaults, flagged players, memory, disk, the deployed commit |
| `/admin/activity` | peak players online per 5 minutes for 7 days and per hour for 31; every UTC day since tracking began (peak and when, average online, distinct players, sign-ups, players and play time per platform); all-time records; accounts made per UTC day |
| `/admin/traffic` | requests per minute for the last hour, totals per route, actions by name and the latest 200 refusals |
| `/admin/players`, `/admin/players/{id}` | every account and profile in brief, with its login, last platform and play time per platform; one player with the stored save |
| `/admin/guilds`, `/admin/guilds/{id}` | guilds in brief; one guild with its members, applications and chat |
| `/admin/chat/world`, `/admin/reports` | the world chat history and the newest 500 abuse reports |

Every player also carries `battle_checks`: battles finished, those whose claimed outcome the server's replay
contradicted, battles left unfinished, and how many of the last 64 battles mismatched or were left unfinished. A player
with 16 or more of those is `flagged` and listed in the overview, newest mismatch first. While the flag lasts, a battle
reported wrong or never reported settles as a defeat; a correct report is still paid in full, and enough of them lift
the flag. A client a release behind the battle simulation also mismatches, so check `client` before acting on a flag.

A player is online for 5 minutes after their last authorised request. The history lives in `activity.json` and is
sampled once a minute; traffic counters start over with the process.

Clients name their build and platform in `X-Hod-Client: HeroesOfDragonAge/<version> <platform>`, where the platform
is `web`, `macos`, `windows` or `linux` (`other` for anything else). A client without it is `desktop` when its
`User-Agent` names the client and `unknown` otherwise. Play time is the time between a player's authorised requests on
one platform while they come less than 5 minutes apart; a longer gap or a change of platform starts a new session.
Online clients poll at least once a minute, so this tracks time in the game, and Local Game is never counted. Totals per
player and platform (seconds, sessions, first and last request) live in `play.json`, written with the activity
sample; pruned guests, removed players and deleted accounts leave it.

## Client data

The client's rule tables, `characters.json` and golden battle corpus are embedded from `internal/catalog/data` and
`internal/battle/testdata`. `scripts/sync-client-data.sh` copies them from the client, from `HOD_CLIENT_DIR` when set.
`go test` fails when the copies drift from the client checkout next to this one. Run the script after the client
changes `data/` or runs `make golden`.

The wire contract is shared with the client's `source/backend.c`; change both together.

## API

| Method | Path | |
| --- | --- | --- |
| `GET` | `/healthz` | liveness |
| `GET` | `/v1/time` | `{"server_time"}` in unix seconds |
| `GET` | `/v1/client` | `{"latest", "minimum", "download_url", "server_time"}`, plus `maintenance_at` while a restart is announced |
| `POST` | `/v1/players` | creates a guest, answering `201 {"player_id", "secret", "server_time"}` |
| `POST` | `/v1/sessions` | `{"player_id", "secret"}` answers `{"token", "player_id", "server_time"}` |
| `POST` | `/v1/logins` | `{"login", "password"}` signs a device in, answering `{"player_id", "secret", "server_time"}` with a key of its own |
| `GET` | `/v1/players/{id}/account` | `{"player_id", "login", "created_at", "devices"}`; `login` is empty for a guest |
| `POST` | `/v1/players/{id}/account/login` | `{"login", "password"}` gives a guest its login, once |
| `POST` | `/v1/players/{id}/account/password` | `{"current_password", "new_password", "secret"}` signs out every device but the one holding `secret` |
| `POST` | `/v1/players/{id}/account/logout` | `{"secret"}` revokes that device's key and closes its session |
| `POST` | `/v1/players/{id}/account/delete` | `{"password"}`, empty for a guest; see [Accounts](#accounts) |
| `GET` | `/v1/players/{id}/profile` | the save JSON, revision in `X-Profile-Revision` |
| `PUT` | `/v1/players/{id}/profile` | uploads the save; `If-Match: 0` creates it |
| `POST` | `/v1/players/{id}/store/purchases` | `{"request_id", "pack", "currency", "price", "scripted"}` |
| `POST` | `/v1/players/{id}/refills` | `{"request_id", "kind": "energy" or "stamina"}`; fills the pool for 3 gems (energy) or 6 (stamina), the same price every time |
| `POST` | `/v1/players/{id}/actions` | `{"request_id", "action", ...}` |
| | `/v1/players/{id}/guild…`, `/guilds…`, `/reports` | guilds, chat, Onslaught, duels and abuse reports; see `internal/api/server.go` |
| `GET` | `/v1/players/{id}/pvp/ladder` | `{"players": [{"id", "name", "level", "trophies", "renown_rank", "vault_tier"}], "weekly": {"week", "seconds_left", "rank", "reward": {"week", "rank", "gems"}, "finished": {"week", "rank", "gems", "claimed"}}}`: up to 100 other named players who have fought PvP, most trophies first; the seconds left in the ladder week, the caller's current ladder rank (0 until they have fought PvP) and, when the week that just ended pays them, `finished` with its rank, gems and whether they claimed it. `reward` repeats it only while unclaimed, for v0.34 and v0.35 clients that claim from a popup |
| `GET` | `/v1/players/{id}/pvp/ladder/{rival}` | that rival's Proving Grounds defence, in the shape of a guild duel opponent (see [Battle replay](#battle-replay)); fight it with `battle_start` and `"duel": "<rival>"` |
| `GET` | `/v1/players/{id}/pvp/event/ladder/{rival}` | that rival's event defence, the same shape; fight it with `battle_start`, `"duel": "<rival>"` and `"event": true` |
| `GET` | `/v1/players/{id}/pvp/event/ladder` | `{"cycle", "players": [{"id", "name", "banners", "renown_rank", "vault_tier"}], "results": [{"cycle", "rank"}]}`: up to 250 other named players holding banners in the running event, most banners first, and the final rank of each of the caller's unclaimed finished events. A running event's rank counts the bots and these players with more banners. A finished event's final rank counts the bots and every stored player who finished it with more banners, whatever their squads or name are now, so it is the same whenever it is claimed; a rank below the reward table pays its last tier. A finished event can be claimed until 8 more events have begun |
| `POST` | `/v1/players/{id}/chat/world/messages` | `{"after", "text"}` posts an optional line and answers `{"messages", "last_message_id"}` |

Player routes need `Authorization: Bearer <token>`. Profile uploads, purchases, refills, actions and guild creation
also need `If-Match: <revision>`. Calls that grant or spend answer `{"revision", "profile", "granted"}`, and the client
loads that profile in place of its own. A repeated `request_id` replays the first answer without charging again.

Text that players write is one line, as in the client's text fields: player names, guild names, descriptions,
messages of the day, applications and chat lines refuse control characters such as newlines, NUL and escape, format
characters such as bidi overrides and isolates and zero-width spaces (a zero-width joiner inside an emoji sequence
excepted), line and paragraph separators, and blank-looking characters such as the Hangul filler and the blank Braille
pattern. Player names, guild names and chat lines also need something visible, and a player name cannot start or end
with a space. A guild name is taken when an existing one reads the same with those characters, variation selectors and
spaces left out, whatever the case. Text stored before these rules still loads, and a description or message of the day
sent back unchanged is still accepted. Abuse reports quote stored text and take none of their own.

| Status | Meaning |
| --- | --- |
| `401` | wrong secret or expired token; the client opens a new session, and a device whose key was revoked returns to its sign-in screen. `/v1/logins` answers `wrong_credentials` for an unknown login and for a wrong password alike |
| `403` | `wrong_password` on an account route |
| `404` | unknown player; the client creates a new guest |
| `409` | stale revision; carries the current one. On account routes `login_taken`, `has_login` or `no_login` |
| `422` | refused: `{"error", "code"}`, plus `revision` and `profile` on economy calls; codes such as `cant_afford`, `inventory_full`, `already_claimed`, `squad_changed`, `outcome_mismatch` or `maintenance`, and the original `GuildResponseCode` names for guilds |
| `428` | missing `If-Match` |
| `426` | client older than `-min-client-version`; never sent to builds without a version tag |
| `429` | rate limited, with `Retry-After`; limits are in `internal/api/limits.go` |
| `503` | every password-hashing slot is busy; retry after `Retry-After` |

## Economy

The server is the only writer of the economy. A profile `PUT` is refused with `422` when any key, at any depth, holds
an upper-case letter or a non-ASCII character: Go's JSON decoder matches field names case-insensitively, including
`ſ` for `s` and `K` (Kelvin) for `k`, so `"trophieſ"` beside the server's `"trophies"` would be read as the trophy
count. It is also refused when the merged save cannot be read back as a PvP defence, such as `squads` that is not a
list of hero instance lists. Otherwise it is merged: the client's copy is kept, but the server's
values win for account currencies, levels and timers, store counters, Nexus, campaign, missions, expeditions,
`timed_quests`, PvP, gear, runes, Renown perks, talent builds, the Vault, the roster's heroes with their progression,
and any tutorial step already finished. Gear is counted only on heroes in the roster, one entry per hero: an entry for
any other instance, or a second entry for the same hero, is dropped with its items, uploaded or stored, and a hero the
server hands out never inherits an entry left at its instance. A rune activates only if the activation (`expire_at`
less the rune's duration) falls before it left the inventory, and starter runes leave the inventory 30 days after the
first upload on the server's clock. Anything that grants or spends is an action, handled in
`internal/economy/actions.go`:

- Battles: `battle_start`, `battle`, `pvp_match`, `pvp_defend`
- Heroes: `consume`, `fortify`, `remove_fortify`, `ascend`, `star_merge` with `{"target", "copies"}`
- Expeditions: `expedition_start`, `expedition_claim`, `expedition_recall`
- Bounties: `quest_claim`, `quest_swap`, `quest_chest`
- Renown: `renown_upgrade`
- Talents: `talents_set` with `{"squad", "talents"}`
- Level pace: `level_pace_choose` with `{"pace": "classic" or "accelerated"}`, once per new account
- Vault: `vault_deposit` and `vault_withdraw` with `{"gems"}`, `vault_claim`
- Nexus: `nexus_unlock`, `nexus_award`, `nexus_reset`
- Gauntlet: `gauntlet_unlock`, `gauntlet_reset`; its battles are `battle_start` with `"mode": "gauntlet"`, `"gauntlet"`
  (the map) and `"step"`
- Rewards: `mission_claim`, `pvp_event_claim`, `pvp_ladder_claim` with `{"week"}`, `tutorial_reward`
- Items: `gear_sell`, `gear_prestige`, `rune_prestige`, `rune_craft`

Each player starts at most 30 battles at once, then one more every 10 seconds, 360 an hour; the busiest real players
start under 200. A `battle_start` past that gets `429` with `Retry-After` and changes nothing; the client treats it as
an unreachable server and sends it again with the same `request_id`. A resent `request_id` and a start refused for a
stale revision do not count. Limited starts are listed in `/admin/traffic` with the code `rate_limited`.

Pack rolls, PvP matches and battle seeds are rolled on the server from random state it never sends, so reloading a
save cannot predict or reroll them. Every purchase, action, operator grant and guild award starts its rolls from fresh
`crypto/rand` bits mixed into the stored `store_rng`, so the outcomes a player has seen do not predict the next ones.

A pack offered for no gold or gems, such as `free_wisp`, opens once per account in each of its sales: once a year
for a dated sale, once a rotation for a flash pack and once ever for a pack always on sale. A second open in the same
sale is refused with `422 already_claimed`, and an operator reset keeps the record. The scripted tutorial packs are
limited by the tutorial instead.

A Nexus run starts or continues only where the client would offer it. A weekday event (`weekday` in
`nexus_maps.json`) is open while that weekday is today anywhere from UTC-12 to UTC+14, since the server cannot know
the player's zone. Events with no weekday and no key rotate as in the client's `NexusEventScheduled`: three at a time,
moving every `duration` seconds of server time, with 5 minutes of grace after a change; a committed run keeps its event
after it rotates out. A key event with an `unlock_duration` is open for that long (plus the same grace) after
`nexus_unlock`; once it lapses, or its weekday ends everywhere, a committed run is expired as in the client and can only
be reset. Difficulties are not gated, as in the client. `nexus_award` pays only a complete run, the last step won, read
from the server's own run state; a run lost or left part way is forfeited with `nexus_reset`. Both first settle a
Nexus battle the client never reported, so its experience is paid and its win counts toward the run being awarded.

The Gauntlet (`gauntlets.json`, enemies in `gauntlet_rosters.json`) opens for free with `gauntlet_unlock`, for
`max_runs` runs or `unlock_duration` seconds, whichever ends first, and can be opened again only once that is used up.
Battles may still start for the same grace after the time is up. Every `battle_start` costs `node_energy`, retries
included, and there are no revives. A won node pays at once: its gold and account experience, one hero, a chance of gear
and of a Tome, and the first time ever that the map reaches this node its `first_clear` reward and `first_clear_xp`. A
first-clear hero that finds the roster full is paid with a later win, together with that experience. The `gauntlet`
section of the profile holds the unlock, the runs left, the current map and the next `step` (one past the last node once
the map is complete), the `best` node whose first clear is paid and the `completions` of each map; the server owns all
of it. A battle the client never reported is settled and paid by the next start, unlock or reset. A start is refused
with `inventory_full` when the roster has no room for the heroes the node can pay.

The Proving Grounds ladder pays gems once a week (`ladder_rewards` in `pvp_rules.json`; weeks turn on Monday 00:00
UTC). The first player request of a new week closes the week that ended: every named player who has fought PvP gets
the rank the ladder showed them at that moment, counting the bots and the players with more trophies, and the ranks
inside the reward table are kept in `ladder_week.json`. `pvp_ladder_claim` pays the caller's bracket for that week
once. Only the latest closed week can be claimed; a reward left unclaimed lapses when the next week closes. The week
running when the server first starts following weeks is the first one that pays.

A hero at its top tier earns a star by `star_merge`, which spends spare copies of the same hero: 1 copy for each of
the five Bronze stars (`star_rank` 1-5), 2 for each Silver star (6-10) and 3 for each Gold star (11-15). One action can
earn several stars, as long as its copies pay for them exactly: 30 copies take a hero from none to 15. Each star also
costs gold, 500 for a Bronze star, 1,000 for a Silver one and 1,500 for a Gold one (15,000 for all 15); a wallet short of
the whole price is refused with `cant_afford` and nothing is merged. A spare copy is
unstarred, unascended, wears no gear, has no prestige slot or fortify children, is in no squad and is not on an
expedition. Every copy merged is one level above the hero's cap (30 at 15 stars). `unit-level-Default` is first
stretched to 100 rows (the highest catalog cap of 95 and 5 for ascension), then every XP table a hero uses as its
`level_table` gets 30 more rows on its last step: 130 for `unit-level-Default`, 131 for `giant-unit-level-1` and 81
for `unit-level-C-UC`, so each hero reaches its catalog cap plus 35. `star_rank` sits on the roster entry, only while
above 0, and is server-owned; a starred hero cannot be consumed or sacrificed to fortify. It travels with the hero
into replays and duel opponents as `star_rank`, left out at 0.

A new account starts with `account.level_pace` at `choosing` and picks its pace once with `level_pace_choose`. Accounts
without the field, from before the choice existed, are Accelerated and cannot choose. Both paces earn the same XP;
Classic only needs more of it per level, following `classic_levels.json`, whose `xp_to_finish_level` holds the total XP
that finishes each level of the original game. Each Classic level pays `gold_per_level` times the level and the vouchers
`level_rewards` lists for it. The client works those out from the levels in the battle result, so `granted` leaves them
out. Renown ranks follow the XP and PvP opponents follow the level that XP is worth on the Accelerated pace, so neither
depends on the choice. Clients from before the choice cannot open a Classic account.

Account XP is not capped at level 100. Every `levels_per_rank` levels of XP is one Renown rank (`renown.json`), and
each rank is one point for `renown_upgrade` to spend on a perk. Perks that add up to more than the earned rank are
read as no perks at all. The battle perks `power_pct`, `health_pct` and `crit_permille` are retired, since talents
replaced them: a rank bought in one is ignored when a save is read, which frees its point, and `renown_upgrade` refuses
all three with `unavailable`. `renown.json` still lists them.

Talents (`talents.json`) are one build for each of the 12 squads, kept in the server-owned `talents` section as
`{"squads": [{"<talent id>": rank}, ...]}`. Account XP earns the points, one at each step of `point_xp`, and every
squad spends all of them on its own. `talents_set` takes `squad` (0-11) and `talents`, the squad's whole new build; `{}`
clears it. It costs nothing and can be sent at any time. A row opens once the rows above it in the same tree hold its
`points`, and a `choose_one` row gives one of its perks for free. A missing or unknown squad, an unknown talent, a rank
outside its limits, a closed row or two perks of one row are refused with `unavailable`, more points than earned with
`cant_afford`, and a refused build changes nothing. A stored build that breaks these rules is read as no talents.

A player has 12 squads. `squads` and `runes.squads` hold the first 4 and `current_squad` points into them, because
clients up to v0.51 refuse a save with any other count. The other 8 are in `extra_squads` and `runes.extra_squads`, and
`selected_squad` is the squad in use, counted over all 12. An upload without `extra_squads` keeps the stored ones.

Every entry about another player carries that player's `renown_rank`, left out at rank 0: guild members, applications
and Onslaught contributions, guild and world chat lines, PvP ladder and event ladder rows, and duel opponents. The
server works it out from the account XP in the stored profile and reads it from no request. Ladders and duel opponents
show the current rank; a guild keeps the rank a member had at their last guild call, and a chat line keeps the rank
its author had when it was posted.

The Vault (`vault.json`) holds gems a player locks away and pays simple interest into the wallet. Each slice of the
balance earns its bracket's `basis_points_per_day`, nothing past the last bracket's `up_to` can be deposited, and
interest stops building `unclaimed_days` after the last `vault_claim`, so one player's yield has a fixed ceiling. A
deposit relocks the whole balance for `lock_days`; withdrawing before that costs `early_withdraw_fee_pct` (rounded up,
and destroyed) plus the interest waiting. Emptying an unlocked Vault pays out the interest waiting. The `vault`
section is server-owned. Entries about another player carry `vault_tier` beside `renown_rank` (1 bronze, 2 silver,
3 gold from `tier_gems`, left out below bronze), worked out from the stored balance. `/admin/overview` sums
`gems.in_wallets`, `gems.in_vaults`, `gems.vault_interest_paid` and `gems.vault_fees_paid` to watch the supply.

## Battle replay

`internal/battle` is a Go port of the client's `source/battle_sim.c`. It keeps float32 math with each product rounded
before it is added, so results do not depend on the CPU fusing multiply-adds.

1. `battle_start` sends the squad, its active runes, the enemy and the game changer. The server checks them against its
   own state and data, refusing a mismatch with `squad_changed` or `opponent_changed`. `squad_index` (0-3, 0 when left
   out) names the squad that fights. Its side must carry the stored build of that squad as
   `"talents": {"<talent id>": rank}`, left out when empty, and no `renown`. A Guild Boss fight sends the whole build
   too, but only talents that raise nothing but power and health work in it. The server then spends the energy or
   stamina and answers `{"battle_id", "seed"}`. PvP opponents come only from `pvp_match` or a `duel`. While the
   tutorial runs, its first two campaign maps refill energy that runs short, and a `tutorial_outcome` of `victory` or
   `defeat` picks a seed with that result; no other battle does either. The server counts those battles and allows the
   8 the client's main tutorial fights plus 4 for restarts; past that a `tutorial_outcome` gets an ordinary seed and
   nothing refills. The count starts over with a reset.
2. `battle` replays the battle and pays the server's result. If the client's claim differs, the battle still settles
   on the replay and the answer is `422 outcome_mismatch`. The client simulates the battle and reports it as soon as
   `battle_start` answers, before it plays the animation, so the time between the two says nothing about the player.
   A battle that is never reported settles at the next `battle_start`, which checks its squad against the heroes as
   they stood before that settlement: the client has not seen the settled battle's XP, so the squad that fought it is
   not refused.
   When the mode refuses the new start, for example because the settled win moved the run past the requested step, the
   `422` still keeps the settled battle: its `profile` is the settled one and its `revision` is one higher.

A duel opponent, a guildmate from `guild/members/{member}/duel` or a ladder rival, is one of the defender's squads read
from their stored profile. An event duel (`"event": true`) meets the first squad; any other duel, and every bot
defence, meets the second squad, or the first while the second fields no hero. The squad fights with its own talents. A
player whose first and second squads field no hero of their roster is left off the Proving Grounds ladder and its
weekly ranks, and one whose first squad fields none is left off the event ladder and out of the running event's ranks,
so nobody listed is out of reach. The answer is `{"id", "name", "level", "trophies", "banners", "renown_rank",
"vault_tier", "units", "runes", "hero_builds": true, "talents"}`; `banners` is an event rival's total in the running
event, left out at 0, and `talents` the build of the squad that defends, left out when empty. Each unit carries
`consume_xp`, `ascended`, `star_rank` (left out at 0), five `gear` slots (an item counts once per hero) and its
`fortify` children beside `slot`, `id`, `tier` and `level`, in the shape of a replay unit. The client sends that squad
back as the `enemy` of `battle_start` with `"hero_builds": true`, and the replay then builds the enemy heroes like the
attacker's: ascension, consume level, fortify, gear and talents. A side without the flag, such as a bot's squad or a
PvE roster, fights on tier and level alone. An older client that leaves the builds or the talents out is refused with
`opponent_changed`, and one that still adds its Renown bonus to its own squad with `squad_changed`, so both need a
client release and a raised `HOD_MIN_CLIENT_VERSION` before they go live.

`pvp_match` answers `granted.match`, and `battle_start` sends its `id` back as `match`. Proving Grounds matchmaking
offers real players when the client asks with `"players": true`: `granted.match.player` is then the defender's id and
`granted.rival` their Proving Grounds defence in the shape above, which `battle_start` checks like any duel opponent.
A client that leaves the flag out gets bots only, and so do event matches and a chosen `bot`.

- A ranked player is offered while their trophies are inside the trophy window (`window_below`, `window_above`), their
  defence can be fought and the caller has not attacked them within `attack_cooldown`. With nobody left, a bot is.
- The same roll keeps offering the same player, so leaving and coming back does not change the opponent. `"next": true`
  spends one of the day's Nexts and passes the player over for the rest of the day.
- `matchmaking.player_attacks_per_day` is how many matched attacks a player takes in any 24 hours before they stop
  being offered. An attack picked from the ladder does not count, and is not held back by it.
- The offer is checked again at `battle_start`. A defender who has since changed squad, left the ladder or met their
  last attacker is refused with `opponent_changed`, and the client asks for another match.
- The trophies are a swap, as in a ladder duel: the defender moves by the exact opposite of the attacker.

A PvP event can carry `squad_rules` in `pvp_rules.json`: a rarity cap (`max_rarity`) or allowed set (`rarities`),
`unique_heroes`, `members` (every hero from one of the listed factions or groups; large creatures have no faction
colour and pass a faction rule) and `sides` (every hero from one side, against a bot of another side). The bots of
such an event field only pool squads the rule allows, including the `events_only` squads the client's builder adds
for thin pools. `pvp_match` takes the squad's `side` (0 when the event has none) and stores it on the match;
`battle_start` refuses a squad that breaks the event's rule or fits another side with `422 squad_not_allowed`, before
any stamina is spent and without using up the match. An event duel has no match and takes no side from the client: its
squad must keep the running event's rule and fit one side whole, as the client judges it. The client checks the same
rule before it sends anything.

PvP battles replay under the PvP rules (`stat_budget.json` and `stat_budget_heroes.json`) while `battle.stat_budget`
in `pvp_rules.json` is on, as it ships. `scale_stats` in `stat_budget.json` picks the mode. Off, as it ships, heroes
fight on their original stats and only the heroes listed in `stat_budget_heroes.json` are trimmed: their stats, status
chances, ally grants and passive values are cut to the listed percent. On, the stat budget scales every hero and the
list is a handicap table. Changing a switch or the list changes the PvP simulation, so it needs a client release that
carries the same data and a raised `HOD_MIN_CLIENT_VERSION`. The economy and API tests run their one- and two-hero
fixture squads with the rule off, because such a squad cannot win a levelled battle.

The golden tests replay `internal/battle/testdata/battle_replays.json`, recorded by the C simulation. They require the
same outcome, crits and SHA-256 of the action timeline.

## License

The code in this repository is licensed under the GNU Affero General Public License v3.0 (AGPL-3.0-only); see `LICENSE`.

Heroes of Dragon Age is a trademark of Electronic Arts. The original game data, art, audio, fonts and APK that the
game reads or downloads are © Electronic Arts Inc. and are not covered by this license. This is a non-commercial fan
project and is not affiliated with or endorsed by Electronic Arts or BioWare.
