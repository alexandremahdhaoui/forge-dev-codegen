{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_files::Place;
use {{ .CratePath }}adapter::run_journal::{Plan, Restore};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::RemoveOtherManagedFilesChange;

impl Restore for RemoveOtherManagedFilesChange {
    fn plan(&self, _programs: &Programs, plan: &mut Plan) -> Result<(), Cause> {
        let kept: Result<Vec<Place>, Cause> = self.request.keep.iter().map(|path| Place::new(&self.directory, path)).collect();
        plan.leave_unchanged(&self.request.unchanged_owners, &self.request.unchanged_owners_hint)?;
        plan.remove_other_managed(&self.directory, &kept?, &self.request.owners)
    }
}
{{ end -}}
