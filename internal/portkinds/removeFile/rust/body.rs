{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_files::Place;
use {{ .CratePath }}adapter::run_journal::{FileVersion, Plan, Restore};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{FileContent, RemoveFile, RemoveFileChange};

impl Restore for RemoveFileChange {
    fn plan(&self, _programs: &Programs, plan: &mut Plan) -> Result<(), Cause> {
        let RemoveFile { path, known } = self.request.clone();
        let known = known.map(|FileContent { mode, content }| FileVersion { mode, content });
        plan.change(Place::new(&self.directory, path)?, known, None)
    }
}
{{ end -}}
