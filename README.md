# Feud

A self-hosted survey party game for two teams in one room: a TV shows the
game and one phone runs it, so nobody has to sit out as the host.

## Features

- Open the site on a TV, scan its QR code with a phone, and that phone
  becomes the controller for the whole evening. Nobody else needs a phone.
- Set up two teams on the phone: name them, add, rename and remove players,
  drag players between teams, or shuffle them. Uneven teams are fine.
- Play full games: face-offs with physical buzzers, play or pass, rotating
  turns, three strikes, steals, double and triple rounds, a 300-point target
  and sudden death.
- Type what a player says and the game judges it: it ignores case,
  punctuation, plurals and small spelling mistakes, accepts extra wordings
  from the answer metadata, asks for a more specific answer when a guess
  could mean several answers, and doesn't strike an answer already on the board.
- Hidden answers never leave the server, so the person holding the phone
  plays on equal terms.
- Fast Money for the winning team: a timer, quick entry with pass and
  return, fixing typos after the clock, duplicate detection for the second
  player, and a dramatic reveal toward 200 points.
- Round summaries, a winner celebration and a highlights screen with
  individual awards and the evening's standings.
- A game menu on the phone to pause, undo, correct a ruling, change who is
  answering, adjust scores, skip a question, hand the controller to another
  phone, or end the game.
- Refreshing a screen, losing the connection or restarting the server
  doesn't lose the game. Questions already played aren't repeated.
- A Christmas theme for the holidays, with falling snow, fairy lights, a
  waving Santa, answers wrapped as snowy presents and sleigh bells. It's set
  with `FEUD_THEME`; the classic look is the default.

## Requirements

- Go 1.27.4
- Docker, to run the test stage or the container
- The survey files (see [Questions](#questions)), or the built-in made-up
  questions for trying it out

## Getting started

```bash
APP_ENV=dev FEUD_QUESTIONS=demo go run ./cmd/feud serve
```

Open <http://localhost:3200> on the computer acting as the TV and scan the QR
code with a phone on the same network. The QR code uses the address the TV
opened, so open the TV page by the computer's network address (for example
`http://192.168.1.20:3200`) rather than `localhost` when pairing a real phone.

Press **F** on the TV for full screen and click once to turn on sound. Press
**P** to show a new pairing code if the controller phone is lost.

`go run ./cmd/feud help` lists the other commands. `feud check` loads the
question files and prints counts, never their content.

## Configuration

Everything is read from the environment.

| Variable | Default | Meaning |
|---|---|---|
| `APP_ENV` | | `prod`, or `dev` for readable logs and a `.dev` data folder |
| `FEUD_ADDR` | `:3200` | Address to listen on |
| `FEUD_DATA_DIR` | `/data`, or `.dev` when `APP_ENV=dev` | Folder for the SQLite database |
| `FEUD_QUESTIONS` | `<data folder>/questions` | Folder with the question files, or `demo` for the built-in made-up questions |
| `FEUD_CLIENT_IP_HEADER` | | Header holding the client's address behind a proxy, for rate limits |
| `FEUD_VERSION` | `dev` | Version it reports |
| `FEUD_THEME` | `classic` | How the TV and controller look: `classic`, or `christmas` for snow, Santa and sleigh bells |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

### Questions

The survey files aren't in this repository, since they'd give the answers
away. The questions folder holds:

| File | Required | Contents |
|---|---|---|
| `questions.json` | yes | The catalogue: each question's `id`, `question`, `survey_qualifiers` and `answers` (`id`, `rank`, `text`, `points`) |
| `question-metadata.json` | yes | A list of `question_id`, `include`, `primary_category` and `game_modes` (`main_game`, `fast_money`, `sudden_death`) |
| `answer-metadata.json` | no | Extra accepted wordings and clarification triggers, described below |

Without `answer-metadata.json`, guesses are judged against the survey wording
alone. With it, the file looks like this:

```json
{
  "schema_version": "1.0.0",
  "groups": { "SLEEP": ["slept in", "slept late"] },
  "questions": [
    {
      "question_id": "q_…",
      "answers": [{ "answer_id": "q_…_a02", "accept": ["@SLEEP", "snoozed"] }],
      "clarify": [{ "guess": "bug", "answer_ids": ["q_…_a01", "q_…_a02"] }],
      "reject": ["bun"]
    }
  ]
}
```

- `accept` lists more wordings for an answer; `@NAME` stands for every
  wording in the group `NAME`.
- `clarify` lists guesses that could mean several answers: the player is
  asked to be more specific instead of getting a strike.
- `reject` lists guesses that must never count, even if they're spelled like
  an answer.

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
