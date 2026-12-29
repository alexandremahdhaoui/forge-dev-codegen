use crate::controller::{BellControllerImpl, BellMethods, BellPorts, ControllerError};
use crate::types::bell_messages::RingBellRequest;
use crate::types::visit::Visit;

impl BellMethods for BellControllerImpl {
    fn ring(&self, ports: &BellPorts, input: Visit) -> Result<(), ControllerError> {
        ports.bell_client.ring_bell(RingBellRequest { guest: input.guest })?;

        Ok(())
    }
}
