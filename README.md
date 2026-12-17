# Domestic Dispute

Domestic Dispute is a self-hosted survey party game for two teams in one
room: a TV shows the game and one phone runs it, so nobody has to sit out as
the host.

## Features

- Open the site on a TV, scan its QR code with a phone, and that phone
  becomes the controller for the whole evening. Nobody else needs a phone.
- Set up two teams on the phone: name them, add, rename and remove players,
  drag players between teams, or shuffle them. Uneven teams are fine.
- Play full games: face-offs with physical buzzers, play or pass, rotating
  turns, three strikes, steals, double and triple rounds, a 300-point target
  and sudden death.
- Type what a player says and the game judges it: it ignores case,
  punctuation, accents, plurals (even "knives" for "knife"), other forms of a
  word ("prayers" for "pray"), and small spelling mistakes in longer words,
  accepts other wordings from the answer metadata and each alternative of an
  answer such as `Beer/Wine`, asks for a more specific answer when a guess is
  too broad or could mean several answers, and doesn't strike an answer
  already on the board.
- Hidden answers never leave the server, so the person holding the phone
  plays on equal terms.
- Fast Money for the winning team: five questions that can always reach
  200 points together, a timer, quick entry with pass and return, fixing
  typos after the clock, duplicate detection for the second player (another
  wording of the same answer counts too), and a dramatic reveal.
- Round summaries, a winner celebration and a highlights screen with
  individual awards and the evening's standings.
- A game menu on the phone to pause, undo, correct a ruling, change who is
  answering, adjust scores, skip a question, hand the controller to another
  phone, or end the game.
- Refreshing a screen, losing the connection or restarting the server
  doesn't lose the game. Questions already played aren't repeated.
- A Christmas theme for the holidays, with falling snow, fairy lights, a
  waving Santa, answers wrapped as snowy presents, crossed candy canes for
  wrong answers and sleigh bells. It's set with `DOMESTIC_DISPUTE_THEME`; the
  classic look is the default.

## Requirements

- Go 1.27.5
- Docker, to run the test stage or the container
- The survey files (see [Questions](#questions)), or the built-in made-up
  questions for trying it out

## Getting started

```bash
APP_ENV=dev DOMESTIC_DISPUTE_QUESTIONS=demo go run ./cmd/domestic-dispute serve
```

Open <http://localhost:3200> on the computer acting as the TV and scan the QR
code with a phone on the same network. The QR code uses the address the TV
opened, so open the TV page by the computer's network address (for example
`http://192.168.1.20:3200`) rather than `localhost` when pairing a real phone.

Press **F** on the TV for full screen and click once to turn on sound. Press
**P** to show a new pairing code if the controller phone is lost.

`go run ./cmd/domestic-dispute help` lists the other commands.
`domestic-dispute check` loads the question files and prints counts, never
their content, and exits with 1 if they aren't ready. To check a real
questions folder against the judge, again printing counts and IDs only:

```bash
DOMESTIC_DISPUTE_QUESTIONS=/path/to/questions go test -run TestCatalogue -v ./internal/judge
```

## Configuration

Everything is read from the environment.

| Variable | Default | Meaning |
|---|---|---|
| `APP_ENV` | | `prod`, or `dev` for readable logs and a `.dev` data folder |
| `DOMESTIC_DISPUTE_ADDR` | `:3200` | Address to listen on |
| `DOMESTIC_DISPUTE_DATA_DIR` | `/data`, or `.dev` when `APP_ENV=dev` | Folder for the SQLite database |
| `DOMESTIC_DISPUTE_QUESTIONS` | `<data folder>/questions` | Folder with the question files, or `demo` for the built-in made-up questions |
| `DOMESTIC_DISPUTE_CLIENT_IP_HEADER` | | Header holding the client's address behind a proxy, for rate limits |
| `DOMESTIC_DISPUTE_VERSION` | `dev` | Version it reports |
| `DOMESTIC_DISPUTE_THEME` | `classic` | How the TV and controller look: `classic`, or `christmas` for snow, Santa and sleigh bells |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `HTTP_TRUSTED_PROXIES` | (none) | The proxy in front of the server whose `CF-Connecting-IP` and `CF-Ray` headers are believed: container names, addresses or narrow ranges, comma-separated. Name the one tunnel container, never a whole network |
| `HTTP_DIRECT_CLIENTS` | `false` | `true` logs the connection's own address for a request that doesn't come through a trusted proxy. Set it for a local run without a proxy, never behind one |
| `HTTP_MONITORS` | (none) | The uptime checker's addresses as Cloudflare sees them, comma-separated. Its successful checks, sent with a `Sonar/` User-Agent, aren't logged; failed ones are, with `monitor: true` |
| `HTTP_HOSTS` | (none) | The host names written in the request log, comma-separated, such as `dispute.example.com`. Requests for other hosts are logged without one |

### Logs

Logs are JSON lines on stderr, in [blackboxlog](https://github.com/lsariol/blackboxlog)'s
format, or readable text with `APP_ENV=dev`.

Each request is logged once, when it completes, as a record with `event`
`http` and `action` `request`: the path without its query, the matched route
(such as `GET /r/{code}`), method, status, outcome, duration and sizes. Path
segments other than the site's own words, such as a pairing code, are written
as `{id}`, and the query, which carries a screen's session and token, is never
logged. A TV's or phone's live connection is one request, logged when it
closes. Health checks and static files aren't logged. The visitor's address,
`client_ip`, is logged only when it can be verified: from a trusted proxy that
also sends a valid `CF-Ray`, or from the connection itself with
`HTTP_DIRECT_CLIENTS=true`. A setting the request log can't use stops the
server at startup with an error naming it.

Each game is logged when it starts and when it leaves play, as a record with
`event` `game`:

| `action` | When | Fields |
|---|---|---|
| `started` | The controller starts a game from the lobby | `player_count` |
| `completed` | The game leaves play: after the highlights, by *End game*, or when the controller ends the evening | `player_count`, `round_count` (main-game rounds played to the end), `outcome` (`ok` when a team had won, `aborted` when it ended before that), `duration_ms` (since the start) |

Each record has an `event_id` that is the same whenever the same game's start,
or end, is logged again, and reveals neither the session nor the game. Only
counts are logged: never team or player names, guesses, answers, pairing codes,
tokens or addresses. A game is logged once even when screens reconnect, the
server restarts, or the controller undoes the start and starts again. A game
still in play when its session expires is never logged as completed, and a
crash between saving a game and logging it loses that record rather than
repeating it. Example records are in
[internal/server/testdata/events](internal/server/testdata/events).

### Questions

The survey files aren't in this repository, since they'd give the answers
away. The questions folder holds all three:

| File | Contents |
|---|---|
| `questions.json` | The catalogue: each question's `id`, `question`, `survey_qualifiers` and `answers` (`id`, `rank`, `text`, `points`) |
| `question-metadata.json` | A list of `question_id`, `include`, `primary_category` and `game_modes` (`main_game`, `fast_money`, `sudden_death`) |
| `answer-metadata.json` | Other accepted wordings and clarification triggers for each included question, described below |

Only questions with `include` set are played, each only in its
`game_modes`. The answer metadata refers to the catalogue's IDs:

```json
{
  "questions": [
    {
      "question_id": "q_…",
      "answers": [{ "answer_id": "q_…_a02", "aliases": ["slept in", "snoozed"] }],
      "clarifications": [{ "guess": "bug", "answer_ids": ["q_…_a01", "q_…_a02"] }]
    }
  ]
}
```

- `aliases` lists other wordings that count as the answer.
- `clarifications` lists guesses too broad to rule on: the player is asked
  to be more specific instead of getting a strike, even when the guess names
  a single answer. A guess that is exactly one answer's complete survey
  wording is accepted all the same.

A survey answer with alternatives, such as `Beer/Wine` or `Cheat on
wife/husband`, also accepts each alternative on its own. Slashes in
abbreviations such as `24/7` or `w/` are left alone. Spelling mistakes are
forgiven only in longer words, and a guess that could mean two answers equally
well asks for a more specific answer rather than picking one.

The made-up questions in [internal/questions/demo](internal/questions/demo)
show all three files.

## Development

```bash
go test ./...
docker build --target test .   # gofmt, vet and the tests with the race detector, as before a deploy
```

To run the container locally with the made-up questions:

```bash
docker network create spark   # once
docker compose -f docker-compose.yml -f docker-compose.dev.yml up --build
```

Then open <http://localhost:3201>.

## Deployment

`docker-compose.yml` is written for [Lighthouse](https://github.com/lsariol/lighthouse),
which deploys each version tag. It expects an external Docker network named
`spark`, a data folder mounted at `/data` that user `10001` can write to, and
the question files in `/data/questions`. Changes are listed in
[CHANGELOG.md](CHANGELOG.md).

## License

See [LICENSE](LICENSE).
