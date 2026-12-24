{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_files::Place;
use {{ .CratePath }}adapter::run_journal::{FileVersion, Plan, Restore};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::WriteManagedFileChange;

impl Restore for WriteManagedFileChange {
    fn plan(&self, _programs: &Programs, plan: &mut Plan) -> Result<(), Cause> {
        let mode = self.request.mode;
        let content = self.request.content.clone();
        plan.write_managed(Place::new(&self.directory, &self.request.path)?, FileVersion { mode, content })
    }
}
{{ end -}}
