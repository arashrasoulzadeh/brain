# Leaderboards

[Authoritative manifest](../../plugins/leaderboards/plugin.yaml). Every project has its own leagues and scores. The same league ID can exist in multiple projects without sharing data.

## Administrator

Install and enable leaderboards 0.1.0 for the project, approve its declared capabilities and grant the operator create/inspect access. Open the **Leaderboards** workspace, create a league with an ID (for example gold) and a display name, then select a league to inspect its top ten and player count.

For player endpoints, enable Auth and Access Management and grant the authenticated player principal the leaderboards.score and leaderboards.read operations for the desired league (or an explicitly approved wildcard). Auth identity must also be authorized. The host resolves the project and user session; the player never supplies a user ID.

## Developer

Use the project's base URL and a Bearer user session.

| Method and route | JSON body | Response |
| --- | --- | --- |
| POST /{project}/leaderboards/leagues (operator) | {"leagueId":"gold","name":"Gold"} | leagueId, name, totalPlayers |
| PUT /{project}/leaderboards/leagues/gold/score | {"score":1250} | leagueId, userId, score |
| GET /{project}/leaderboards/leagues/gold | none | leagueId, name, top10, current, totalPlayers |
| GET /{project}/leaderboards/leagues/gold/admin (operator) | none | top10, totalPlayers and league details |

The project HTTP routes return JSON directly with Cache-Control: no-store to prevent stale or cached player-specific rankings. The admin action transport wraps the same result in its standard worker response. Each ranked entry has rank, userId and score. Ranks are one-based; higher scores rank first. Equal scores sort by the project-scoped user ID in ascending lexical order (distinct ranks). The current entry is returned even if the player is not in the top ten; it is null before their first submission. Empty leagues return an empty array. A score is the current absolute nonnegative safe integer, not a delta or personal best. Submitting a lower score replaces the old one.

## Example payloads

Create a league with an operator bearer token, using the project route:

```json
{"leagueId":"gold","name":"Gold"}
```

Submit a score using a project-user bearer token and PUT to the league's score route:

```json
{"score":1250}
```

GET the league with the same user token. An example response for a league with two players:

```json
{
  "leagueId":"gold",
  "name":"Gold",
  "totalPlayers":2,
  "top10":[
    {"rank":1,"userId":"demo:alice","score":1500},
    {"rank":2,"userId":"demo:bob","score":1250}
  ],
  "current":{"rank":2,"userId":"demo:bob","score":1250}
}
```

## Limitations

League data uses durable project/plugin/resource snapshots with compare-and-swap protection against conflicting writes. A concurrent modification may require retrying the current score submission; the endpoint does not provide sequence-number ordering for delayed requests. Duplicate league creation is rejected. No schema migration is necessary for the existing plugin_state table.

This first version is capped at 1,000 players per league and a 512 KiB stored snapshot; ranking sorts the bounded snapshot. It is not a large-scale ranked-index implementation. Scores are self-reported: clients can cheat. Use a separately authorized server-owned scoring flow for competitive rewards. No automatic season reset, league deletion, or player-facing league discovery is included in this version.
