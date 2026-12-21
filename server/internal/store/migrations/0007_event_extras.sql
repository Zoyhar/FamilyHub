-- An event's located place, as JSON {"id","address","lat","lng"}; `location` keeps the name shown.
ALTER TABLE events ADD COLUMN place TEXT;

-- Comments and photos on events use object_type 'event' and object_id "<event id>" for a one-off
-- event, or "<series id>/<occurrence start>" for one occurrence of a repeating event.
CREATE TRIGGER events_feedback AFTER DELETE ON events
BEGIN
    DELETE FROM comments WHERE object_type = 'event'
        AND (object_id = OLD.id OR substr(object_id, 1, length(OLD.id) + 1) = OLD.id || '/');
    DELETE FROM photos WHERE object_type = 'event'
        AND (object_id = OLD.id OR substr(object_id, 1, length(OLD.id) + 1) = OLD.id || '/');
END;
