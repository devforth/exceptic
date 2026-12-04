// The looks of headings (a page's title, a section's, a group's) and EditableTitle's types (a .ts
// module, so pages and eslint resolve them).

/** A page's title: the h1 of PageHeading, EditableTitle, the login and the 404 page. */
export const titleClasses = 'text-h1 font-bold wrap-break-word';

/** A section's h2: a Card's title, the MCP page's connected apps, the issue page's event. */
export const sectionTitleClasses = 'text-h2 font-bold';

/** The small uppercase heading of a group (ActionList, FormGroup). */
export const groupTitleClasses = 'text-label font-bold tracking-[.06em] text-muted uppercase';

/** A title renamed in place as a field of the page's form: its name, rules and problem. */
export type TitleField = {
	/** The field's accessible name: "Project name". */
	label: string;
	/** The input name, which a refusal's field problem is matched by. */
	name?: string;
	maxlength?: number;
	pattern?: string;
	placeholder?: string;
	/** The problem of a refused value: opens the field. */
	error?: string;
};
