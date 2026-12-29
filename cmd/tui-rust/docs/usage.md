# tui-rust

tui-rust is a forge-dev generator that writes the terminal driver of a Rust
program. The driver draws frames, reads keys and calls the controllers of the
program. A frame is the picture on the screen.

A person writes the terminal document and the controllers. The types for frames
and keys stand in `controllers.yaml`, and hexagonal-rust writes them into
`src/types`. No controller sees the terminal.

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
width: 12
height: 6
tickMs: 100
prompt: enter
keys:
  left:
    - h
    - left
  right:
    - l
    - right
  quit:
    - q
calls:
  key:
    method: Board.press
  line:
    method: Board.enter
  tick:
    method: Board.tick
```

| Key | Meaning |
|---|---|
| `width` and `height` | the size of the first frame, each from 1 to 200 |
| `tickMs` | the time in milliseconds that the driver waits for a key, from 1 to 60000 |
| `prompt` | the key that opens the prompt, the place where a user types a line |
| `keys` | a map from each action to its keys |
| `calls` | the controller method behind each input |

A key is one character or one of `backspace`, `down`, `enter`, `escape`,
`left`, `right`, `space` and `up`. Two uses of one key are refused by name. Every
key of the table above is required, so the document shows the complete key map.

## Types and controllers

```yaml
types:
  Frame:
    rows:
      list: string
    status: string
    message: string
  Key:
    enum:
      - left
      - right
      - quit
  KeyPress:
    frame: Frame
    key: Key
  Line:
    frame: Frame
    text: string
  Step:
    frame: Frame
    ends: boolean
  Tick:
    frame: Frame
controllers:
  Board:
    methods:
      enter:
        input: Line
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
| `key` | after a key of an action | `key` with the name of the action, and `frame` |
| `line` | after the user types a line at the prompt | `text`, and `frame` |
| `tick` | before the first frame, and when no key arrives within `tickMs` | `frame` |

Every method answers a step with the fields `frame` and `ends`. The driver draws
the frame and waits for the next input. The program ends without a new frame
when `ends` is true.

The enum of the field `key` and the actions in `keys` must agree. The generator
refuses an action that the enum lacks and a value of the enum without a key. The
field `frame` of an input may be left out, because a controller can keep its own
state behind a port.

`rows`, `status` and `message` are the fields of a frame. The first frame holds
`height` rows with `width` spaces. The driver draws at most `height` rows, then
the status, the message and the prompt.

The keys `request` and `reply` of a call map other field names, as in the guide
of rest-rust. The types and the controllers have any name. A method with
`subject: true`, a method with `changes: true`, a method with `stream` and a
method without an answer are refused.

## Ports

A controller reads a file, the clock or a store through a port, and
`controllers.yaml` lists the ports of each controller. `tui.yaml` stays the same,
because the driver only calls the controller. An error of a port ends the program
after the driver restored the terminal, and the message names the port and the file.

```yaml
settings:
  boardDir:
    type: string
    format: directory
    default: "{homeDir}/boards"
    description: Directory that holds the first board in the file first.txt
types:
  Frame:
    rows:
      list: string
    status: string
    message: string
  Step:
    frame: Frame
    ends: boolean
  Tick:
    frame: Frame
controllers:
  Board:
    ports:
      - kind: readFile
        spec:
          directory: boardDir
    methods:
      tick:
        input: Tick
        answer: Step
```

## Prompt

The key in `prompt` opens the prompt. The driver writes the typed characters
below the message. Backspace erases one character, and escape closes the prompt.
Enter closes the prompt and hands the text to the method of `line`.

Control C ends the program without a call of a controller. A key without an
action does nothing.

## Driver

`TuiDriver::new` takes the struct `TuiDriverParts`. The struct holds the
configuration in `config` and one field for each controller, such as
`board_controller`. The configuration key `tick_ms` changes the
time of the tick.

The terminal needs `width` columns and `height` plus 3 lines, because the
status, the message and the prompt stand below the frame. `bind` refuses a
smaller terminal, and the error names the needed size and the size of the
terminal. When a user makes the window too small later, the driver shows the
needed size instead of the frame until the window is large enough again. The
driver writes this message in lines that fit the small window, and a very small
window shows only a size such as `12x9`. The driver ignores every key in a window
that is too small, except Control C, which ends the program. A terminal that
reports the size 0 has an unknown size, and the driver accepts it.

The driver turns the line wrap of the terminal off. A line that is too long never
continues on the next line, and the last column of the window shows the last
character of the line. The terminal counts columns and not characters, so a wide
character, such as a Chinese letter, counts as two columns.

`bind` prints the needed size as `TUI <columns>x<lines>`, for example `TUI 12x9`
for the document above. Then `bind` turns raw mode on and opens the alternate
screen. `serve` runs the loop in a blocking task of tokio, so the other drivers
of the program continue. The driver restores the terminal after a normal end,
after an error, after a panic and when a bound driver is dropped.

`stop_with` takes the receiver of a channel. After a message on this channel the
driver ends within 100 ms like after Control C, unless a controller still works.
The main of hexagonal-rust sends this message after the signal SIGTERM.

An error of a controller ends `serve`, and the error names the input.

## Files

| File | Holds |
|---|---|
| `mod.rs` | the driver |
| `zz_generated_wire.rs` | the frame and the step of the driver and their conversions |
| `zz_generated_cell.yaml` | the cell manifest that hexagonal-rust reads |

The wiring turns the driver on.

```yaml
drivers:
  tui:
    enabled: true
```

## Crates in Cargo.toml

The cell needs `crossterm`, `thiserror` and `tokio`. The generator refuses a
missing crate by name.

`demo/tui-rust` in this repository is a complete program. Its test starts the
driver inside a terminal, presses keys, reads the frames and compares the
settings of the terminal before and after. The program `script` of util-linux
opens this terminal.
