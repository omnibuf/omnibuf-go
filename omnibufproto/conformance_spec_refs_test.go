package omnibufproto_test

import (
	"regexp"
	"testing"
)

type specRef struct {
	section string
	approx  bool
}

// validSpecAnchors enumerates the section anchors defined in omnibuf.com/src/pages/spec/v1.astro
// (Wire Format Specification v1).
var validSpecAnchors = map[string]bool{
	"#sec-1":    true,
	"#sec-1-1":  true,
	"#sec-1-2":  true,
	"#sec-2":    true,
	"#sec-3":    true,
	"#sec-3-1":  true,
	"#sec-3-2":  true,
	"#sec-3-3":  true,
	"#sec-4":    true,
	"#sec-4-1":  true,
	"#sec-4-2":  true,
	"#sec-5":    true,
	"#sec-5-1":  true,
	"#sec-6":    true,
	"#sec-6-1":  true,
	"#sec-6-2":  true,
	"#sec-6-3":  true,
	"#sec-6-4":  true,
	"#sec-6-5":  true,
	"#sec-6-6":  true,
	"#sec-6-7":  true,
	"#sec-7":    true,
	"#sec-7-1":  true,
	"#sec-7-2":  true,
	"#sec-8":    true,
	"#sec-8-1":  true,
	"#sec-8-2":  true,
	"#sec-9":    true,
	"#sec-10":   true,
	"#sec-11":   true,
	"#sec-11-1": true,
	"#sec-11-2": true,
	"#sec-11-3": true,
	"#sec-11-4": true,
}

var specAnchorPattern = regexp.MustCompile(`#sec-[0-9]+(?:-[0-9]+)?`)

// validVectorSpecRefs maps every valid conformance vector to the specification
// section(s) it enforces. Entries marked approx: true point to the closest
// section where the enforced behavior is currently under-specified or only
// documented in CONFORMANCE.md.
var validVectorSpecRefs = map[string]specRef{
	// Category A: Prefix-Varint bit-width boundaries
	"varint_zero":             {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},
	"varint_1b_max_127":       {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},
	"varint_2b_min_128":       {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},
	"varint_2b_max_16383":     {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},
	"varint_4b_min_16384":     {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},
	"varint_4b_max_536870911": {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},
	"varint_9b_min_536870912": {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},
	"varint_9b_max_uint64":    {section: "§3.1 (#sec-3-1), §3.2 (#sec-3-2), §6.1 (#sec-6-1)"},

	// Category B: ZigZag signed integer boundaries
	"zigzag_minus_one":           {section: "§4.1 (#sec-4-1), §4.2 (#sec-4-2), §6.1 (#sec-6-1)"},
	"zigzag_plus_one":            {section: "§4.1 (#sec-4-1), §4.2 (#sec-4-2), §6.1 (#sec-6-1)"},
	"zigzag_1b_boundary_neg64":   {section: "§4.1 (#sec-4-1), §4.2 (#sec-4-2), §6.1 (#sec-6-1)"},
	"zigzag_2b_boundary_pos64":   {section: "§4.1 (#sec-4-1), §4.2 (#sec-4-2), §6.1 (#sec-6-1)"},
	"zigzag_2b_boundary_neg8192": {section: "§4.1 (#sec-4-1), §6.1 (#sec-6-1)"},
	"zigzag_4b_boundary_pos8192": {section: "§4.1 (#sec-4-1), §6.1 (#sec-6-1)"},
	"zigzag_int_min_max":         {section: "§4.1 (#sec-4-1), §6.1 (#sec-6-1), §11.1 (#sec-11-1)"},
	"zigzag_int_max_extremes":    {section: "§4.1 (#sec-4-1), §6.1 (#sec-6-1), §11.1 (#sec-11-1)"},

	// Category C: IEEE-754 floats & fixed-width integers
	"float_negative_zero":     {section: "§6.3 (#sec-6-3)"},
	"float_pos_infinity":      {section: "§6.3 (#sec-6-3)"},
	"float_neg_infinity":      {section: "§6.3 (#sec-6-3)"},
	"float_nan_canonical":     {section: "§6.3 (#sec-6-3)"},
	"float_subnormal_and_max": {section: "§6.3 (#sec-6-3)"},
	"float_max_values":        {section: "§6.3 (#sec-6-3)"},

	// Category D: Strings & bytes boundaries
	"string_utf8_multilingual_emoji": {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5)"},
	"string_len_127_max_1b_varint":   {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4)"},
	"string_len_128_min_2b_varint":   {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4)"},

	// Category E: Container length prefix boundaries
	"container_len_252_string_packet": {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4)"},
	"container_len_253_string_packet": {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4)"},

	// Category F: Sparse field streams & field lookup
	"sparse_empty_message":              {section: "§2 (#sec-2)"},
	"sparse_only_field_14":              {section: "§5.1 (#sec-5-1), §7 (#sec-7)"},
	"sparse_odd_fields_1_3_5_7_9_11_13": {section: "§5 (#sec-5), §7 (#sec-7)"},

	// Category G: Submessages, WireArray, WireMap
	"complex_submsg_arr_and_sorted_map": {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §6.6 (#sec-6-6)"},

	// Category H: Self-describing Field #0 metadata
	"self_describing_field0_sparse":                       {section: "§8.1 (#sec-8-1), §8.2 (#sec-8-2)"},
	"self_describing_high_field_numbers_wraparound_guard": {section: "§5 (#sec-5), §5.1 (#sec-5-1), §8.2 (#sec-8-2)"},

	// Category I: Canonical PeerUpdate cross-engine equivalence
	"peer_update_canonical_4way_equivalent": {section: "§9 (#sec-9), §11.1 (#sec-11-1), §11.3 (#sec-11-3)"},

	// Category J: Deep nested messages
	"nested_recursive_tree_6_levels":                   {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"nested_3level_submsg_arr_cluster_rack_server_nic": {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5)"},
	"nested_mixed_sizes_and_empty_submsgs":             {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5)"},

	// Category K: Concatenation & out-of-order merge
	"concat_two_messages_full_merge":             {section: "§2 (#sec-2)"},
	"concat_two_self_describing_field0_messages": {section: "§2 (#sec-2), §8.2 (#sec-8-2)"},

	// Category L: Selective field splicing
	"peer_update_splice_grow_middle_fields":            {section: "§7.2 (#sec-7-2), §11.2 (#sec-11-2), §11.3 (#sec-11-3)"},
	"peer_update_splice_shrink_middle_fields":          {section: "§7.2 (#sec-7-2), §11.2 (#sec-11-2), §11.3 (#sec-11-3)"},
	"test_all_types_splice_grow_every_type":            {section: "§7.2 (#sec-7-2), §11.2 (#sec-11-2), §11.3 (#sec-11-3)"},
	"test_all_types_splice_shrink_every_type":          {section: "§7.2 (#sec-7-2), §11.2 (#sec-11-2), §11.3 (#sec-11-3)"},
	"test_all_types_splice_concat_dedup_and_new_field": {section: "§2 (#sec-2), §7.2 (#sec-7-2), §11.2 (#sec-11-2)"},

	// Category M: Edge cases
	"edge_utf8_codepoint_boundaries":          {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"edge_integer_extremes":                   {section: "§3.1 (#sec-3-1), §4.1 (#sec-4-1), §6.1 (#sec-6-1), §6.3 (#sec-6-3)"},
	"edge_integer_positive_extremes":          {section: "§3.1 (#sec-3-1), §4.1 (#sec-4-1), §6.1 (#sec-6-1)"},
	"edge_empty_collections_and_empty_submsg": {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §6.6 (#sec-6-6)"},
	"edge_overlong_varints_every_position":    {section: "§3.3 (#sec-3-3)"},

	// Category N: Cold-review hardening
	"embedded_submsg_over_16kib_shift":              {section: "§3.3 (#sec-3-3), §6.4 (#sec-6-4)"},
	"cascading_nested_submsg_over_16kib_shift":      {section: "§3.3 (#sec-3-3), §6.4 (#sec-6-4)"},
	"repeated_submsg_over_127_elements":             {section: "§3.1 (#sec-3-1), §6.5 (#sec-6-5)"},
	"float_neg_zero_in_submsg_and_repeated_submsg":  {section: "§6.3 (#sec-6-3)"},
	"known_field_mismatched_wire_type_skipped":      {section: "§2 (#sec-2)"},
	"unknown_wire_extended_high_ext_type_0x80_0xff": {section: "§6.7 (#sec-6-7), §10 (#sec-10)"},
	"field0_empty_string_clears_inherited_name":     {section: "§8.2 (#sec-8-2)"},
	"field0_children_single_map_dup_key_replaces":   {section: "§2 (#sec-2), §6.6 (#sec-6-6), §8.2 (#sec-8-2)"},
	"field0_children_two_blocks_merge":              {section: "§8.2 (#sec-8-2)"},

	// Category O: Multi-language audit hardening
	"utf8_vs_utf16_surrogate_map_sort_order":       {section: "§6.6 (#sec-6-6), §11.2 (#sec-11-2)"},
	"uint64_int64_above_53bit_precision":           {section: "§6.1 (#sec-6-1), §6.3 (#sec-6-3), §11.2 (#sec-11-2)"},
	"audit_float_neg_zero_seed":                    {section: "§6.3 (#sec-6-3)"},
	"audit_float_pos_zero_reset_after_neg_zero":    {section: "§2 (#sec-2), §6.3 (#sec-6-3)"},
	"float_scientific_threshold_values":            {section: "§6.3 (#sec-6-3), §11.2 (#sec-11-2)"},
	"concat_4seg_valid_submsg_and_containers":      {section: "§2 (#sec-2)"},
	"blind_map_bool_key_with_array_and_map_values": {section: "§6.2 (#sec-6-2), §6.6 (#sec-6-6)"},
	"tree_depth_18_valid_self_describing_cap":      {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},

	// Category P: Protobuf Editions (2023, 2024, 2026)
	"editions_2023_empty":                              {section: "§2 (#sec-2), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2023_explicit_zeros":                     {section: "§11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2023_implicit_vs_explicit_presence":      {section: "§11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2023_full_and_open_enum":                 {section: "§4.1 (#sec-4-1), §6.5 (#sec-6-5), §6.6 (#sec-6-6), §11.4 (#sec-11-4)"},
	"editions_2023_oneof_last_wins_and_child":          {section: "§2 (#sec-2), §4.1 (#sec-4-1), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2024_empty":                              {section: "§2 (#sec-2), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2024_explicit_zeros":                     {section: "§11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2024_implicit_vs_explicit_presence":      {section: "§11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2024_full_and_open_enum":                 {section: "§4.1 (#sec-4-1), §6.5 (#sec-6-5), §6.6 (#sec-6-6), §11.4 (#sec-11-4)"},
	"editions_2024_oneof_last_wins_and_child":          {section: "§2 (#sec-2), §4.1 (#sec-4-1), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2026_empty":                              {section: "§2 (#sec-2), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2026_explicit_zeros":                     {section: "§11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2026_implicit_vs_explicit_presence":      {section: "§11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2026_full_and_open_enum":                 {section: "§4.1 (#sec-4-1), §6.5 (#sec-6-5), §6.6 (#sec-6-6), §11.4 (#sec-11-4)"},
	"editions_2026_oneof_last_wins_and_child":          {section: "§2 (#sec-2), §4.1 (#sec-4-1), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2026_oneof_submsg_cleared_then_reopened": {section: "§2 (#sec-2), §6.4 (#sec-6-4), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},
	"editions_2026_explicit_neg_zero_double":           {section: "§6.3 (#sec-6-3), §11.1 (#sec-11-1), §11.4 (#sec-11-4)"},

	// Category Q: SIMD boundaries, 9-byte tags, Field #0 merge, and exact depth limits
	"simd_utf8_boundaries_straddling_16_32_64":    {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4), §6.5 (#sec-6-5), §6.6 (#sec-6-6)"},
	"valid_max_field_number_536870911_9byte_tag":  {section: "§3.1 (#sec-3-1), §5 (#sec-5), §5.1 (#sec-5-1)"},
	"valid_bool_array_65_elements_simd_boundary":  {section: "§6.2 (#sec-6-2), §6.5 (#sec-6-5)"},
	"field0_single_block_two_children_maps_merge": {section: "§6.6 (#sec-6-6), §8.2 (#sec-8-2)"},
	"field0_trailing_after_data_fields":           {section: "§2 (#sec-2), §8.2 (#sec-8-2)"},
	"valid_exact_depth_32_submsg":                 {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},

	// Category R: Round 2 adversarial hardening
	"overlong_field0_tag_2b_and_9b":                {section: "§3.3 (#sec-3-3), §8.2 (#sec-8-2)"},
	"blind_all_8_map_key_types_extremes":           {section: "§6.1 (#sec-6-1), §6.2 (#sec-6-2), §6.3 (#sec-6-3), §6.6 (#sec-6-6)"},
	"blind_json_control_chars_and_field0_escaping": {section: "§6.4 (#sec-6-4), §6.6 (#sec-6-6), §8.2 (#sec-8-2), §11.2 (#sec-11-2)"},
	"blind_float_decimal_threshold_1e_minus_5":     {section: "§6.3 (#sec-6-3), §6.5 (#sec-6-5), §11.2 (#sec-11-2)"},
	"blind_empty_extended_containers":              {section: "§6.5 (#sec-6-5), §6.6 (#sec-6-6), §6.7 (#sec-6-7)"},
	"wire_map_submsg_dup_key_replaces_not_merges":  {section: "§6.4 (#sec-6-4), §6.6 (#sec-6-6)"},
	"empty_containers_concat_after_nonempty":       {section: "§2 (#sec-2), §6.5 (#sec-6-5), §6.6 (#sec-6-6)"},
	"nested_submsg_concat_field0_then_data":        {section: "§2 (#sec-2), §6.4 (#sec-6-4), §8.2 (#sec-8-2)"},
	"concat_submsg_and_dup_map_keys_all_tiers":     {section: "§2 (#sec-2), §6.4 (#sec-6-4), §6.5 (#sec-6-5), §6.6 (#sec-6-6)"},

	// Category S: Cross-language security audit regression vectors
	"audit_s_middle_non_ascii_strings_9_to_64":      {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §6.6 (#sec-6-6)"},
	"audit_s_split_repeated_array_segments":         {section: "§2 (#sec-2), §6.4 (#sec-6-4), §6.5 (#sec-6-5)"},
	"audit_s_map_u64_duplicate_keys_above_53bit":    {section: "§2 (#sec-2), §6.1 (#sec-6-1), §6.6 (#sec-6-6)"},
	"audit_s_empty_array_of_map_concat_string_keys": {section: "§2 (#sec-2), §6.5 (#sec-6-5), §6.6 (#sec-6-6)"},
}

// invalidCaseSpecRefs maps every invalid wire conformance case to the
// specification section(s) it enforces (or the closest approximation when
// approx: true).
var invalidCaseSpecRefs = map[string]specRef{
	// Core malformed / truncated / bounds / depth cases
	"malformed_truncated_1b_of_2b_tag":                  {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"malformed_truncated_2b_of_4b_tag":                  {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"malformed_truncated_2b_varint_payload":             {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"malformed_truncated_4b_varint_payload":             {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"malformed_truncated_9b_varint_payload":             {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"malformed_string_length_exceeds_packet":            {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"malformed_bytes_uint64_max_length_overflow":        {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"malicious_uint_arr_inner_varint_size_mismatch":     {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"malicious_string_arr_inner_len_exceeds_outer":      {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"malicious_submsg_outer_len_exceeds_packet":         {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"malicious_submsg_inner_truncated_field":            {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"malicious_submsg_arr_elem_len_exceeds_array":       {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"malicious_submsg_arr_truncated_elem_len":           {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"malicious_submsg_arr_corrupt_inner_element":        {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"malformed_truncated_fixed32":                       {section: "§6.3 (#sec-6-3), §10 (#sec-10)"},
	"malformed_truncated_fixed64":                       {section: "§6.3 (#sec-6-3), §10 (#sec-10)"},
	"malformed_fixed32_arr_unaligned_byte_len":          {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"malformed_fixed64_arr_unaligned_byte_len":          {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"malformed_wire_extended_empty_body":                {section: "§6.7 (#sec-6-7), §10 (#sec-10)"},
	"malformed_wire_map_count_exceeds_body":             {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"malicious_wire_map_trailing_bytes":                 {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"malformed_field0_wrong_wire_type":                  {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
	"malicious_field0_corrupt_fields_map":               {section: "§8.1 (#sec-8-1), §10 (#sec-10)"},
	"malicious_field0_corrupt_children_map":             {section: "§8.1 (#sec-8-1), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"malicious_nested_submsg_depth_40_bomb":             {section: "§10 (#sec-10)"},
	"malformed_field_number_exceeds_max_protobuf_29bit": {section: "§5 (#sec-5), §10 (#sec-10)"},

	// Reserved Prefix-Varint first-byte patterns
	"reserved_varint_0x08_in_tag":            {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_0x08_in_uint_value":     {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_0x10_in_tag":            {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_0x10_in_uint_value":     {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_0x80_in_tag":            {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_0x80_in_uint_value":     {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_0xf8_in_tag":            {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_0xf8_in_uint_value":     {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_in_string_length":       {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_in_array_count":         {section: "§3.1 (#sec-3-1), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"reserved_varint_in_map_count":           {section: "§3.1 (#sec-3-1), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"reserved_varint_in_unknown_field_value": {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},
	"reserved_varint_in_nested_submsg":       {section: "§3.1 (#sec-3-1), §10 (#sec-10)"},

	// Invalid UTF-8 in WireString
	"invalid_utf8_lone_ff":              {section: "§6.4 (#sec-6-4), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_utf8_overlong_nul":         {section: "§6.4 (#sec-6-4), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_utf8_surrogate":            {section: "§6.4 (#sec-6-4), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_utf8_above_max_codepoint":  {section: "§6.4 (#sec-6-4), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_utf8_truncated_sequence":   {section: "§6.4 (#sec-6-4), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_utf8_in_string_array":      {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_utf8_in_map_key":           {section: "§6.4 (#sec-6-4), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_utf8_in_map_value":         {section: "§6.4 (#sec-6-4), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_utf8_in_nested_submsg":     {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_utf8_in_field0_type_name":  {section: "§8.1 (#sec-8-1), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"invalid_utf8_in_field0_field_name": {section: "§8.1 (#sec-8-1), §8.2 (#sec-8-2), §10 (#sec-10)"},

	// Blind-decode wire-shape consistency & Field #0 name collisions
	"shape_change_uint_then_string":   {section: "§2 (#sec-2)"},
	"shape_change_submsg_then_uint":   {section: "§2 (#sec-2)"},
	"shape_change_array_element_type": {section: "§2 (#sec-2), §6.5 (#sec-6-5)"},
	"shape_change_map_value_type":     {section: "§2 (#sec-2), §6.6 (#sec-6-6)"},
	"field0_name_collision":           {section: "§8.2 (#sec-8-2)"},

	// Invalid WireArray / WireMap headers, bool bytes, counts, and boundaries
	"array_element_type_bool_true":     {section: "§6.2 (#sec-6-2), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"array_element_type_16":            {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"array_bool_byte_2":                {section: "§6.2 (#sec-6-2), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"array_bool_byte_ff":               {section: "§6.2 (#sec-6-2), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"array_trailing_bytes_after_count": {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"array_count_exceeds_body":         {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"array_empty_body":                 {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"map_key_type_3":                   {section: "§6.2 (#sec-6-2), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_8":                   {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_9":                   {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_11":                  {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_12":                  {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_13":                  {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_14":                  {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_15":                  {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_key_type_16":                  {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_value_type_bool_true":         {section: "§6.2 (#sec-6-2), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_bool_key_byte_2":              {section: "§6.2 (#sec-6-2), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_empty_body":                   {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"map_header_only_two_bytes":        {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},

	// Malformed unknown containers and fixed-width array count/size mismatches
	"unknown_wire_array_short_body":        {section: "§6.5 (#sec-6-5), §7 (#sec-7), §10 (#sec-10)"},
	"unknown_wire_map_short_body":          {section: "§6.6 (#sec-6-6), §7 (#sec-7), §10 (#sec-10)"},
	"unknown_wire_extended_empty_body":     {section: "§6.7 (#sec-6-7), §7 (#sec-7), §10 (#sec-10)"},
	"fixed32_array_size_mismatch_short":    {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"fixed32_array_size_mismatch_trailing": {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"fixed64_array_size_mismatch_short":    {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},

	// Field #0 placement & nested depth
	"field0_wrong_wire_type_mid_packet": {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
	"field0_corrupt_after_valid_field0": {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
	"field0_corrupt_inside_submsg":      {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
	"nested_array_depth_34_bomb":        {section: "§10 (#sec-10)"},

	// Cold-review invalid cases
	"bool_array_invalid_byte_0x02":                {section: "§6.2 (#sec-6-2), §6.5 (#sec-6-5), §7 (#sec-7), §10 (#sec-10)"},
	"string_array_trailing_bytes":                 {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"uint32_array_trailing_bytes":                 {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"map_str_uint_trailing_bytes":                 {section: "§6.6 (#sec-6-6), §10 (#sec-10)"},
	"fixed32_array_trailing_byte":                 {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"bool_array_trailing_byte":                    {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"concat_split_corrupt_submsg":                 {section: "§2 (#sec-2), §6.4 (#sec-6-4), §10 (#sec-10)"},
	"field0_wrong_wire_type_uint":                 {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
	"field0_corrupt_inner_varint":                 {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
	"field0_children_depth_exceeded":              {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
	"blind_nested_array_inner_elem_type_conflict": {section: "§2 (#sec-2), §6.5 (#sec-6-5)"},

	// Audit invalid cases
	"concat_4seg_split_corrupt_submsg":        {section: "§2 (#sec-2), §6.4 (#sec-6-4), §10 (#sec-10)"},
	"field0_invalid_utf8_field_name":          {section: "§8.1 (#sec-8-1), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"field0_key_zero_invalid":                 {section: "§5 (#sec-5), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"field0_key_exceeds_max_field":            {section: "§5 (#sec-5), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"field0_unknown_wire_string_invalid_utf8": {section: "§7 (#sec-7), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"submsg_depth_33_exceeded_all_tiers":      {section: "§10 (#sec-10)"},
	"unknown_wire_string_invalid_utf8":        {section: "§7 (#sec-7), §10 (#sec-10)"},

	// Protobuf Editions invalid cases
	"editions_2023_invalid_utf8":                 {section: "§6.4 (#sec-6-4), §10 (#sec-10), §11.4 (#sec-11-4)"},
	"editions_2024_invalid_utf8":                 {section: "§6.4 (#sec-6-4), §10 (#sec-10), §11.4 (#sec-11-4)"},
	"editions_2026_invalid_utf8":                 {section: "§6.4 (#sec-6-4), §10 (#sec-10), §11.4 (#sec-11-4)"},
	"editions_2026_truncated_delimited_child":    {section: "§6.4 (#sec-6-4), §10 (#sec-10), §11.4 (#sec-11-4)"},
	"editions_2026_invalid_tag_64bit_wraparound": {section: "§3.1 (#sec-3-1), §5 (#sec-5), §10 (#sec-10), §11.4 (#sec-11-4)"},

	// Category Q invalid cases: 64-bit wraparound, SIMD lane boundaries, overwritten invalid UTF-8, mixed depth, Field #0
	"invalid_tag_64bit_upper_bits_wraparound":           {section: "§3.1 (#sec-3-1), §5 (#sec-5), §10 (#sec-10)"},
	"invalid_string_len_64bit_wraparound":               {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_array_count_64bit_wraparound":              {section: "§3.1 (#sec-3-1), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_utf8_simd_offset_15_surrogate":             {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_utf8_simd_offset_31_above_max":             {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_utf8_simd_offset_64_tail_truncated":        {section: "§6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_utf8_simd_string_array_past_64b":           {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_utf8_simd_map_key_past_64b":                {section: "§6.4 (#sec-6-4), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_utf8_overwritten_duplicate_string":         {section: "§2 (#sec-2), §6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_bool_array_simd_offset_64_byte_0x02":       {section: "§6.2 (#sec-6-2), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_uint32_array_simd_offset_32_reserved_0x08": {section: "§3.1 (#sec-3-1), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_uint32_array_simd_trailing_byte":           {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_map_bool_value_byte_0x02":                  {section: "§6.2 (#sec-6-2), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_mixed_container_depth_33":                  {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_field0_wrong_wire_type_on_type_name":       {section: "§8.1 (#sec-8-1), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"invalid_field0_nested_field0":                      {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},

	// Category R invalid cases: segment smuggling, zero-len extended collections, bad nested elem/map, overlong bad Field #0
	"invalid_submsg_segment_boundary_smuggling":    {section: "§2 (#sec-2), §6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_wire_array_extended_zero_len_element": {section: "§6.5 (#sec-6-5), §6.7 (#sec-6-7), §10 (#sec-10)"},
	"invalid_wire_map_extended_zero_len_value":     {section: "§6.6 (#sec-6-6), §6.7 (#sec-6-7), §10 (#sec-10)"},
	"invalid_submsg_array_elem2_bad_utf8":          {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_map_submsg_val_truncated":             {section: "§6.4 (#sec-6-4), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_overlong_field0_wrong_wire_type":      {section: "§3.3 (#sec-3-3), §8.2 (#sec-8-2), §10 (#sec-10)"},

	// Category S invalid cases: security audit regression suite
	"invalid_signed_neg10_bytes_length_loop_guard":        {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_signed_neg10_submsg_length_loop_guard":       {section: "§3.1 (#sec-3-1), §6.4 (#sec-6-4), §10 (#sec-10)"},
	"invalid_signed_neg1_array_count_wrap":                {section: "§3.1 (#sec-3-1), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_signed_neg1_map_count_wrap":                  {section: "§3.1 (#sec-3-1), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_canonical_array_oom_amplification_7b":        {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_canonical_submsg_array_oom_amplification":    {section: "§6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_unknown_wire_string_array_bad_utf8":          {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_unknown_wire_submsg_bad_utf8":                {section: "§6.4 (#sec-6-4), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_mismatched_known_field_wire_string_bad_utf8": {section: "§2 (#sec-2), §6.4 (#sec-6-4), §7 (#sec-7), §10 (#sec-10)"},
	"invalid_inner_field0_overflows_submsg_boundary":      {section: "§6.4 (#sec-6-4), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"invalid_field0_children_map_wrong_value_type":        {section: "§6.6 (#sec-6-6), §8.1 (#sec-8-1), §8.2 (#sec-8-2), §10 (#sec-10)"},
	"invalid_depth_32_submsg_with_scalar_array":           {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_nested_array_of_submsg_depth_33":             {section: "§6.4 (#sec-6-4), §6.5 (#sec-6-5), §10 (#sec-10)"},
	"invalid_empty_array_of_map_then_mismatched_key_wt":   {section: "§2 (#sec-2), §6.5 (#sec-6-5), §6.6 (#sec-6-6), §10 (#sec-10)"},
	"invalid_cross_block_field0_nested_submsg_collision":  {section: "§8.2 (#sec-8-2), §10 (#sec-10)"},
}

func validateSpecSectionAnchors(t *testing.T, caseName, specSection string) {
	t.Helper()
	anchors := specAnchorPattern.FindAllString(specSection, -1)
	if len(anchors) == 0 {
		t.Fatalf("conformance case %q spec_section %q must reference at least one #sec-* anchor", caseName, specSection)
	}
	for _, anchor := range anchors {
		if !validSpecAnchors[anchor] {
			t.Fatalf("conformance case %q references unknown spec anchor %q in %q", caseName, anchor, specSection)
		}
	}
}

func applySpecAnnotations(t *testing.T, vectors []ConformanceVector, invalid []InvalidWireCase) {
	t.Helper()

	seenValid := make(map[string]bool, len(vectors))
	for i := range vectors {
		name := vectors[i].Name
		ref, ok := validVectorSpecRefs[name]
		if !ok {
			t.Fatalf("valid conformance vector %q is missing a spec_section entry in validVectorSpecRefs", name)
		}
		validateSpecSectionAnchors(t, name, ref.section)
		vectors[i].SpecSection = ref.section
		vectors[i].SpecApprox = ref.approx
		seenValid[name] = true
	}
	for name := range validVectorSpecRefs {
		if !seenValid[name] {
			t.Fatalf("orphaned spec_section entry %q in validVectorSpecRefs", name)
		}
	}

	seenInvalid := make(map[string]bool, len(invalid))
	for i := range invalid {
		name := invalid[i].Name
		ref, ok := invalidCaseSpecRefs[name]
		if !ok {
			t.Fatalf("invalid conformance case %q is missing a spec_section entry in invalidCaseSpecRefs", name)
		}
		validateSpecSectionAnchors(t, name, ref.section)
		invalid[i].SpecSection = ref.section
		invalid[i].SpecApprox = ref.approx
		seenInvalid[name] = true
	}
	for name := range invalidCaseSpecRefs {
		if !seenInvalid[name] {
			t.Fatalf("orphaned spec_section entry %q in invalidCaseSpecRefs", name)
		}
	}
}
