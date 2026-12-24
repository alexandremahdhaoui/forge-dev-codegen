{{- define "system" -}}
{{ .Header }}

use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};

use {{ .CratePath }}adapter::run_cron;
use {{ .CratePath }}adapter::run_journal::{Plan, Restore, State, Tracked};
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
        if !new.is_empty() && !new.ends_with(b"\n") {
            return Err(Cause::new("the last line of the cron table has no line break"));
        }
        let table = CronTable {
            program: self.program.clone(),
        };
        if plan.change_state(programs, State::CronTable(table), known.clone(), new.clone())? {
            plan.show(ShownChange {
                action: "change".to_string(),
                target: "the cron table".to_string(),
                before: Some(known),
                after: Some(new),
            });
        }
        Ok(())
    }
}

impl Tracked for CronTable {
    fn name(&self) -> String {
        "the cron table".to_string()
    }

    fn read(&self, programs: &Programs) -> Result<Vec<u8>, Cause> {
        run_cron::read_table(programs, &self.program)
    }

    fn write(&self, programs: &Programs, _from: &[u8], _to: &[u8], file_with_to: &Path) -> Result<(), Cause> {
        let command = run_programs::in_its_own_group(programs.command(&self.program, &[file_with_to])?);
        run_programs::answer(command)
            .map(|_| ())
            .map_err(|source| source.during("writing the cron table"))
    }
}
{{ end -}}
