// The mark of an area on a place of the user's own, in the Areas table and the area page's heading
// (MEDI-847). An area on an official place has none.
export function CustomTag() {
  return (
    <span className="custom-tag" title="Only you see this place">
      Custom
    </span>
  );
}
