use crate::controller::{ControllerError, MenuControllerImpl, MenuMethods};
use crate::types::document::Document;
use crate::types::filter::Filter;
use crate::types::finding::Finding;
use crate::types::seller::Seller;
use crate::types::severity::Severity;

impl MenuMethods for MenuControllerImpl {
    fn list_sellers(&self, input: Filter) -> Result<Vec<Seller>, ControllerError> {
        Ok(input.sellers)
    }

    fn offers(&self, input: Document) -> Result<Vec<Finding>, ControllerError> {
        Ok(input
            .sellers
            .iter()
            .map(|seller| Finding {
                path: input.path.clone(),
                line: 1,
                column: 1,
                end_column: 1,
                rule: "offer".to_string(),
                message: format!(
                    "{} in {} sells for {}",
                    seller.name, seller.city, input.currency
                ),
                severity: Severity::Info,
            })
            .collect())
    }
}
