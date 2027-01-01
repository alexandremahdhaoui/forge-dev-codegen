# tui-rust

tui-rust is a forge-dev generator that writes the terminal driver of a Rust
program. The driver draws frames with the crate `ratatui`, reads keys and calls
the controllers of the program. A frame is the picture on the screen.

A person writes the terminal document and the controllers. The types for frames
and keys stand in `controllers.yaml`, and hexagonal-rust writes them into
`src/types`. No controller and no type sees the terminal or `ratatui`.

## The cell

The file `src/driver/tui/forge-dev.yaml` stands inside the cell, and the build
step points `src` at the directory `src/driver/tui`. `wiring.specPath` names the
terminal document. The engine refuses a cell in any other directory.

```yaml
name: demo-tui-rust
kind: tui
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/tui-rust
wiring:
  specPath: ./tui.yaml
```

## The terminal document

```yaml
command: setup
tickMs: 100
keys:
  left:
    - h
    - left
  right:
    - l
    - right
  save:
    - s
  quit:
    - q
calls:
  apply:
    method: Archive.save
  key:
    method: Board.press
  line:
    method: Board.enter
  start:
    method: Board.begin
  tick:
    method: Board.tick
```

| Key | Meaning |
|---|---|
| `command` | the command that opens the screen, optional |
| `tickMs` | the time in milliseconds that the driver waits for a key, from 1 to 60000 |
| `keys` | a map from each action to its keys |
| `calls` | the controller method behind each input |

A key is one character or one of `backspace`, `down`, `enter`, `escape`,
`left`, `right`, `space` and `up`. Two uses of one key are refused by name.

The document has no size of the screen. The driver reads the size of the terminal
and draws the frame again after each change of the size.

## Types and controllers

```yaml
settings:
  boardDir:
    type: string
    format: directory
    default: "{homeDir}/boards"
    description: Directory that holds the boards
types:
  Applied:
    enum:
      - performed
      - declined
      - failed
  BoardState:
    message: string
    rows:
      list: string
    title: string
  EditedDirectory:
    enum:
      - boardDir
  EditedFile:
    directory: EditedDirectory
    path: string
  Frame:
    lines:
      list: Line
    selected: integer
    keys:
      list: KeyHelp
    input:
      optional: string
  Key:
    enum:
      - left
      - right
      - save
      - quit
  KeyHelp:
    key: string
    description: string
  KeyPress:
    key: Key
    state: BoardState
  Line:
    parts:
      list: Part
  Part:
    text: string
    style: Style
  Start:
    rows:
      list: string
    title: string
  Step:
    frame: Frame
    state: BoardState
    ends: boolean
    edits:
      optional: EditedFile
    applies:
      optional: Start
  Style:
    enum:
      - plain
      - strong
      - quiet
      - good
      - warning
      - bad
  Tick:
    applied:
      optional: Applied
    state: BoardState
  Typed:
    state: BoardState
    text: string
controllers:
  Archive:
    ports:
      - kind: writeFile
        spec:
          directory: boardDir
    methods:
      save:
        input: Start
        changes: true
  Board:
    methods:
      begin:
        input: Start
        answer: Step
      enter:
        input: Typed
        answer: Step
      press:
        input: KeyPress
        answer: Step
      tick:
        input: Tick
        answer: Step
```

The driver calls one method for each input.

| Input | Runs | Fields of the input |
|---|---|---|
| `start` | once, before the first frame | the parameters of the command |
| `key` | after a key of an action | `key` with the name of the action, and `state` |
| `line` | after enter while the user types a text | `text`, and `state` |
| `tick` | after `tickMs` without a key, after the editor and after the changes | `state`, and `applied` with the result of the changes |
| `apply` | after `y`, for a step with `applies` | the value of `applies` |

The methods of `start`, `key`, `line` and `tick` answer a step. The method of
`apply` has `changes: true` and no answer.

The enum of the field `key` and the actions in `keys` must agree. The generator
refuses an action that the enum lacks and a value of the enum without a key.

The keys `request` and `reply` of a call map other field names, as in the guide
of rest-rust. The types and the controllers have any name.

## State

A controller keeps nothing between two calls. The field `state` of a step holds
the values that the controller needs again, for example the open page. The type
of `state` is any name below `types`. The driver never reads the state. The
driver hands the state of the last step to the next call of `key`, `line` and
`tick`.

A program that needs no state leaves the field out. The generator refuses an
input with `state` when the step of `start` has none, and an input whose `state`
has another type than the step.

## Frame

| Field | Meaning |
|---|---|
| `lines` | the lines of the screen. A line has parts, and a part has a text and a style |
| `selected` | the number of the selected line. The first line has the number 0 |
| `keys` | the help for the keys of this screen. The help stands in the last line of the terminal |
| `input` | the text that the user types now, optional |

The driver chooses the look of each style.

| Style | Look |
|---|---|
| `plain` | the normal text |
| `strong` | bold |
| `quiet` | dim |
| `good` | green |
| `warning` | yellow |
| `bad` | red |

The screen shows no color when the variable `NO_COLOR` has a value. Bold and dim
text stay.

The screen scrolls, so the selected line is always visible. The last line of the
terminal then also names the place, for example `line 7 of 40`. The driver does
not mark the selected line. The controller writes a mark such as `>` into the
line. A program ends with an error when `selected` names a line that the frame
does not have.

The driver cuts a line that is wider than the terminal. A character such as `日`
needs two columns, and the driver never cuts such a character in its middle. The
driver writes a control character as text, for example `\u{1b}`, so no text of a frame can change
the terminal.

## Typed text

A frame with `input` lets the user type. The driver shows the text at the end of
the selected line and places the cursor behind the text. A character extends the
text and backspace erases the last character. Enter calls the method of `line`
with the text. Every other key keeps its action, so escape can close the input.
A text that is wider than the terminal shows its end.

The value of `input` is the text at the start of the typing. The driver keeps the
typed characters until enter, and no other method gets them.

| Next frame | Typed characters |
|---|---|
| a tick gives a frame with `input` | stay |
| a key gives a frame with the same `input` and the same `selected` | stay |
| a key gives a frame with another `input` or another `selected` | the new `input` replaces them |
| the frame has no `input` | go away, and the input closes |

Without `input` every key runs its action. A key without an action does nothing.
Control C ends the program without a call of a controller.

## Editor

A step with `edits` opens a file in the editor of the user. The value has two
fields.

| Field | Meaning |
|---|---|
| `directory` | the name of a setting with `format: directory`, as a value of an enum |
| `path` | the path of the file below this directory |

A path that leaves the directory is refused, as in each port kind. hexagonal-rust
refuses a value of the enum that names no such setting.

The driver leaves the screen and starts the command in `VISUAL`. Without `VISUAL`
the driver starts the command in `EDITOR`, and without both the driver starts
`vi`. The screen opens again after the editor ends, and the driver calls the
method of `tick`.

The screen tells the user when the file does not exist or when the editor fails.
The program continues after enter. Only a screen with `command` can open an
editor, because hexagonal-rust writes the function that starts the editor into
`src/adapter`.

## Command

`command` names the command that opens the screen. The parameters of the command
fill the input of the method of `start` by their names. The generator refuses a
parameter without a field and a field without a parameter.

`cli.yaml` can declare the same command with flags.

```yaml
parameters:
  rows:
    type: array
    items:
      type: string
    default: []
    description: Rows of the first board
  title:
    type: string
    default: first board
    description: Title of the board
commands:
  setup:
    description: Choose the first board and save the board
    parameters:
      - rows
      - title
    calls: Archive.save
```

| Call | Result |
|---|---|
| `setup` in a terminal | the screen opens |
| `setup --force` | the command of `cli.yaml` runs |
| `setup` without a terminal | the command of `cli.yaml` runs and asks its question |

The method of the command in `cli.yaml` must have `changes: true`, because only
such a command has the flag `--force`. The parameter `force` never reaches the
method of `start`.

A command that only `tui.yaml` names has no flags, and its method of `start` has
no input. The command refuses to run without a terminal.

A screen without `command` starts with the command `serve`, and the wiring turns
the driver on. The method of `start` has no input. This screen cannot have the
input `apply`.

```yaml
drivers:
  tui:
    enabled: true
```

## Changes

A step with `applies` holds the input of the method of `apply`. Nothing on the
disk changes before the user presses `y`.

1. The driver asks the method for its changes and shows the same list as the
   command line.
2. The user reads the list with the arrow keys and presses `y` or `n`.
3. After `y` the driver compares the list again. A list that is different now
   stands on the screen again and needs a new answer.
4. The driver leaves the screen and performs the changes, so a program such as
   git can ask for a password.
5. The screen shows `Done` or the error, and the driver calls the method of
   `tick` after enter.

The call of `tick` directly after the changes gets the result in the optional
field `applied`. Every other call gets no value there.

| Value | Meaning |
|---|---|
| `performed` | the user pressed `y` and the program performed the list, also with problems at the end of the list |
| `declined` | the user pressed `n` or escape |
| `failed` | the method refused before the question, or an error came during the changes |

The program prints each performed list with its result after the screen closes.

## Driver

`TuiDriver::new` takes the struct `TuiDriverParts`.

| Field | Holds |
|---|---|
| `config` | the time of the tick in `tick_ms` |
| `open_the_editor` | the function that opens a file in the editor, only with `edits` in a step |
| `board_controller` | one field for each controller |
| `start` | the input of the method of `start`, only with parameters |
| `review_the_changes` | the function that gives the list of changes, only with `apply` |
| `apply_the_changes` | the function that performs the approved list, only with `apply` |

The main of hexagonal-rust hands both functions of the cell of cli-rust-clap to
the driver, because a driver uses no other driver.

`bind` turns raw mode on and opens the alternate screen. `serve` runs the loop in
a blocking task of tokio. The driver restores the terminal after a normal end,
after an error, after a panic and when a bound driver is dropped.

`stop_with` takes the receiver of a channel. After a message on this channel the
driver ends within 100 ms like after Control C. The main of hexagonal-rust sends
this message after the signal SIGTERM. A controller that still works ends first.
Main waits 5 seconds, then restores the terminal and ends the program.

An error of a controller ends `serve`, and the error names the input. An error of
a port names the port and the file.

## Limits

- A user can change a typed text only at its end.
- The screen needs `/bin/sh` for the editor, so the editor does not open on
  Windows.
- Control C while the changes run lets them continue for at most 5 seconds. Then
  main ends the program with exit code 0, and the next command that changes
  something repairs the unfinished changes.
- The driver does not search the texts of a frame for secrets. A controller must
  not write a secret into a frame.

## Files

| File | Holds |
|---|---|
| `mod.rs` | the driver |
| `zz_generated_wire.rs` | the frame and the step of the driver and their conversions |
| `zz_generated_cell.yaml` | the cell manifest that hexagonal-rust reads |

## Crates in Cargo.toml

The cell needs `ratatui`, `thiserror` and `tokio`. The generator refuses a
missing crate by name. The driver reads the keys through the library `crossterm`
that `ratatui` contains, so `Cargo.toml` does not name `crossterm`. The feature
`crossterm` of `ratatui` is the only one that the driver needs.

```toml
ratatui = { version = "0.30.2", default-features = false, features = ["crossterm"] }
```

`demo/tui-rust` in this repository is a complete program. Its tests start the
program inside a terminal, press keys, read the frames and compare the settings
of the terminal before and after. The program `script` of util-linux opens this
terminal.
