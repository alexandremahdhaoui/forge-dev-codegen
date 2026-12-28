use crate::controller::{ControllerError, NeighborControllerImpl, NeighborMethods, NeighborPorts};
use crate::types::line::Line;
use crate::types::title::Title;

impl NeighborMethods for NeighborControllerImpl {
    fn borrow(&self, ports: &NeighborPorts, input: Title) -> Result<Vec<Line>, ControllerError> {
        Ok(ports.other_desk.lines(&input.title)?.items)
    }
}
