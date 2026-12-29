use crate::controller::{ControllerError, TowerControllerImpl, TowerMethods, TowerPorts};
use crate::types::names::Names;
use crate::types::visit::Visit;

impl TowerMethods for TowerControllerImpl {
    fn ring_for_all(&self, ports: &TowerPorts, input: Names) -> Result<(), ControllerError> {
        let visits = input.names.into_iter().map(|guest| Visit { guest, party: 0 });

        for result in ports.rings.call_in_parallel(visits.collect()) {
            result?;
        }

        Ok(())
    }
}
