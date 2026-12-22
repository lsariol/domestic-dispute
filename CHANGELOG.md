# Changelog

## v0.2.1 (2026-12-21)

### Fixed

- A brief database error no longer makes a TV or phone forget its game: the screen keeps reconnecting instead of starting over. While pairing, it no longer shows as an expired code, and the error is logged.

## v0.2.0 (2026-12-16)

### Added

- Each game is logged when it starts and when it leaves play, as a `game` event with `started` or `completed`, the number of players and rounds, how it ended and how long it took. Only counts are logged, and a game is logged once even across reconnects, restarts and an undone start.
- Each request is logged once, when it completes, as an `http` request event. The visitor's address is logged only when it can be verified through the Cloudflare tunnel, pairing codes in paths are written as `{id}`, and the uptime checker's successful requests, health checks and static files aren't logged. It's set with `HTTP_TRUSTED_PROXIES`, `HTTP_DIRECT_CLIENTS`, `HTTP_MONITORS` and `HTTP_HOSTS`.

### Changed

- Built with Go 1.27.5 and blackboxlog v0.1.1.

## v0.1.0 (2026-12-10)

The first version of Domestic Dispute: a complete game night on a TV and one phone.

### Added

- A TV opens the site, shows a QR code, and the phone that scans it becomes the controller for the evening.
- The phone sets up two teams: names, players, dragging players between teams and shuffling them.
- Full games with face-offs, play or pass, rotating turns, three strikes, steals, double and triple rounds, a 300-point target and sudden death.
- Typed guesses are judged automatically: case, punctuation, accents, plurals such as "knives", other forms of a word such as "prayers" for "pray", and spelling mistakes in longer words are forgiven, other wordings from the answer metadata and each alternative of a compound answer count, and a guess that is too broad or could mean several answers asks for a more specific one.
- Fast Money with five questions that can always reach 200 points together, timers, pass and return, typo fixing after the clock, duplicate detection that recognises other wordings of the same answer, and a reveal.
- Round summaries, a winner celebration and a highlights screen with player awards and the evening's standings.
- A game menu to pause, undo, correct rulings, change who is answering, adjust scores, skip questions and hand the controller to another phone.
- Games survive refreshed screens, lost connections and server restarts, and questions aren't repeated.
- `domestic-dispute check` validates the three question files and prints counts without showing any question or answer.
- A Christmas theme, chosen with `DOMESTIC_DISPUTE_THEME=christmas`: falling snow, fairy lights, a waving Santa and a tree on the welcome screen, answers wrapped as snowy presents, crossed candy canes for wrong answers and sleigh bells.
