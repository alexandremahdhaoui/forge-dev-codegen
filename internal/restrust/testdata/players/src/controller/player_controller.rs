use crate::controller::{ControllerError, PlayerControllerImpl, PlayerMethods};
use crate::types::player::Player;
use crate::types::put_player::PutPlayer;

impl PlayerMethods for PlayerControllerImpl {
    fn put(&self, input: PutPlayer) -> Result<Player, ControllerError> {
        Ok(Player {
            alias: input.alias,
            part: input.part,
            word: input.word,
            blank: input.blank,
            solid: input.solid,
            punctuation: input.punctuation,
            letters: input.letters,
            remark: input.remark,
            labels: input.labels,
            homes: input.homes,
            castle: input.castle,
            places_by_name: input.places_by_name,
            scores: input.scores,
            id: input.id,
            born: input.born,
            seen_at: input.seen_at,
            photo: input.photo,
            level: input.level,
            steps: input.steps,
            rank: input.rank,
            score: input.score,
            warmth: input.warmth,
            share: input.share,
            depth: input.depth,
            friends: input.friends,
            badges: input.badges,
            position: input.position,
        })
    }
}
