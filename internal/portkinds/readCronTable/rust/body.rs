{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_cron;
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;

pub fn read(program: &Path) -> Result<Vec<u8>, Cause> {
    run_cron::read_table(&Programs::default(), program)
}
{{ end -}}
