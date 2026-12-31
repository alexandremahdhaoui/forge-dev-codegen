{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_files::Place;
use {{ .CratePath }}adapter::run_journal::{Plan, Restore};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::RemoveManagedFileChange;

impl Restore for RemoveManagedFileChange {
    fn plan(&self, _programs: &Programs, plan: &mut Plan) -> Result<(), Cause> {
        plan.remove_managed(Place::new(&self.directory, &self.request.path)?, &self.request.owner)
    }
}
{{ end -}}
