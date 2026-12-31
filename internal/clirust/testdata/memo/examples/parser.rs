#![allow(clippy::disallowed_macros, clippy::disallowed_methods, clippy::disallowed_types)]

use memo::driver::cli::command_line;
use memo::driver::cli::program::{Argument, Command, Program};

static PROGRAM: Program = Program {
    name: "keys",
    version: "1.0.0",
    about: "Keep keys",
    flags: &[],
    commands: &[Command {
        name: "put",
        about: "Keep a key",
        arguments: &[
            Argument {
                name: "owner",
                value: "OWNER",
                required: true,
                repeats: false,
                secret: false,
                help: "Owner of the key",
            },
            Argument {
                name: "notes",
                value: "NOTES",
                required: false,
                repeats: true,
                secret: false,
                help: "Notes about the key",
            },
        ],
        flags: &[],
        takes_every_word: false,
        force: Some("Perform the changes without the question"),
    }],
};

fn main() {
    match command_line::read(&PROGRAM, std::env::args_os().skip(1).collect()) {
        Ok(called) => println!("{} {:?} {}", called.command, called.arguments, called.force),
        Err(code) => std::process::exit(code),
    }
}
