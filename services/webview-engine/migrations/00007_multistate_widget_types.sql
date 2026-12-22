-- +goose Up
-- Allow multistate_display and multistate_selector widget types on dashboards.
ALTER TABLE widgets
    DROP CONSTRAINT IF EXISTS widgets_widget_type_check;

ALTER TABLE widgets
    ADD CONSTRAINT widgets_widget_type_check
    CHECK (widget_type IN (
        'lamp',
        'display',
        'switch',
        'button',
        'number_input',
        'graph',
        'multistate_display',
        'multistate_selector'
    ));

-- +goose Down
DELETE FROM widgets
WHERE widget_type IN ('multistate_display', 'multistate_selector');

ALTER TABLE widgets
    DROP CONSTRAINT IF EXISTS widgets_widget_type_check;

ALTER TABLE widgets
    ADD CONSTRAINT widgets_widget_type_check
    CHECK (widget_type IN ('lamp', 'display', 'switch', 'button', 'number_input', 'graph'));
