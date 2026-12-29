{{- define "system" -}}
{{ .Header }}

use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};

use {{ .CratePath }}adapter::run_cron;
use {{ .CratePath }}adapter::run_journal::{Plan, Restore, State, Tracked};
use {{ .CratePath }}adapter::run_names::quoted_path;
use {{ .CratePath }}adapter::run_programs::{self, Programs};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{ShownChange, WriteCronTableChange};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct CronTable {
    program: PathBuf,
}

impl Restore for WriteCronTableChange {
    fn plan(&self, programs: &Programs, plan: &mut Plan) -> Result<(), Cause> {
        let (known, new) = (self.request.known.clone(), self.request.table.clone());
        if has_an_open_line(&new) {
            return Err(Cause::new("the last line of the new cron table has no line break"));
        }
        if has_an_open_line(&known) {
            return Err(Cause::new(
                "the last line of the current cron table has no line break, open the table with crontab -e and save it once",
            ));
        }
        let table = CronTable {
            program: self.program.clone(),
        };
        if plan.change_state(programs, State::CronTable(table), known.clone(), new.clone())? {
            plan.show(ShownChange {
                before: Some(known),
                after: Some(new),
                ..ShownChange::without_content("change the cron table with", quoted_path(&self.program))
            });
        }
        Ok(())
    }
}

fn has_an_open_line(table: &[u8]) -> bool {
    !table.is_empty() && !table.ends_with(b"\n")
}

impl Tracked for CronTable {
    fn name(&self) -> String {
        "the cron table".to_string()
    }

    fn read(&self, programs: &Programs) -> Result<Vec<u8>, Cause> {
        run_cron::read_table(programs, &self.program)
    }

    fn write(&self, programs: &Programs, _from: &[u8], _to: &[u8], file_with_to: &Path) -> Result<(), Cause> {
        run_programs::refuse_a_missing_program(&self.program, None)?;
        let command = run_programs::in_its_own_group(programs.command(&self.program, &[file_with_to])?);
        run_programs::answer(command)
            .map(|_| ())
            .map_err(|source| source.during("writing the cron table"))
    }
}
{{ end -}}
