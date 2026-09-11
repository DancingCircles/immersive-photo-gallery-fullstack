-- Refresh existing documents after interpretations/localized copy are present.
INSERT INTO work_search_documents (work_id, search_text, updated_at)
SELECT work.id,
       trim(concat_ws(' ',
           work.title,
           work.description,
           work.photographer_name,
           COALESCE(interpretation.content, ''),
           COALESCE(interpretation.localized_title, ''),
           COALESCE(interpretation.localized_description, ''),
           COALESCE(analysis.summary, ''),
           COALESCE(analysis.ocr_text, ''),
           COALESCE(analysis.tags::text, ''),
           COALESCE(tags.labels, '')
       )), now()
FROM works work
LEFT JOIN work_analyses analysis ON analysis.work_id = work.id
LEFT JOIN work_interpretations interpretation ON interpretation.work_id = work.id
LEFT JOIN (
    SELECT work_tags.work_id, string_agg(tags.label, ' ' ORDER BY tags.group_name, tags.slug) AS labels
    FROM work_tags JOIN tags ON tags.id = work_tags.tag_id
    GROUP BY work_tags.work_id
) tags ON tags.work_id = work.id
ON CONFLICT (work_id) DO UPDATE SET search_text=EXCLUDED.search_text, updated_at=now();
