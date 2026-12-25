use crate::controller::{ControllerError, HelperControllerImpl, HelperMethods, HelperPorts};
use crate::port::helper_program::HelperProgramError;
use crate::types::lint_answer::LintAnswer;
use crate::types::place::Place;

impl HelperMethods for HelperControllerImpl {
    fn findings(&self, ports: &HelperPorts, input: Place) -> Result<LintAnswer, ControllerError> {
        match ports.helper_program.lint(&input.directory, None) {
            Err(HelperProgramError::NoTool { .. }) => {
                ports.helper_program.forget()?;
                Ok(LintAnswer {
                    findings: Vec::new(),
                    warnings: Some(vec![ports.helper_program.say_hello(1, &input, false, &[])?]),
                })
            }
            answer => Ok(answer?),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::port::failure::Cause;
    use crate::port::helper_program::MockHelperProgram;

    #[test]
    fn an_old_program_gives_its_greeting_as_a_warning() {
        let mut program = MockHelperProgram::new();
        program.expect_lint().returning(|_, _| {
            Err(HelperProgramError::NoTool {
                tool: "lint",
                program: "helper".to_string(),
                source: Cause::new("helper 1 has no tool lint"),
            })
        });
        program.expect_forget().returning(|| Ok(()));
        program.expect_say_hello().returning(|_, _, _, _| Ok("hello".to_string()));
        let place = Place { directory: "a".to_string(), levels: Vec::new() };
        let answer = HelperControllerImpl
            .findings(&HelperPorts { helper_program: &program }, place)
            .unwrap();
        assert_eq!(answer.warnings, Some(vec!["hello".to_string()]));
    }
}
