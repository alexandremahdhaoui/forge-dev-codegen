use crate::controller::{ControllerError, NeighborControllerImpl, NeighborMethods, NeighborPorts};
use crate::port::other_desk::LinesInput;
use crate::types::line::Line;
use crate::types::title::Title;

impl NeighborMethods for NeighborControllerImpl {
    fn borrow(&self, ports: &NeighborPorts, input: Title) -> Result<Vec<Line>, ControllerError> {
        Ok(ports.other_desk.lines(LinesInput { title: input.title })?.items)
    }
}
