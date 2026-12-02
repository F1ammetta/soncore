//! Generates `include/soncore_dsp.h` from the `#[no_mangle] extern "C"`
//! surface so the Go/cgo side never hand-maintains struct layouts.

fn main() {
    let crate_dir = std::env::var("CARGO_MANIFEST_DIR").expect("CARGO_MANIFEST_DIR");
    let out_dir = std::path::Path::new(&crate_dir).join("include");
    std::fs::create_dir_all(&out_dir).expect("create include dir");

    cbindgen::Builder::new()
        .with_crate(&crate_dir)
        .with_language(cbindgen::Language::C)
        .with_include_guard("SONCORE_DSP_H")
        .with_documentation(true)
        .with_pragma_once(true)
        .generate()
        .expect("cbindgen failed")
        .write_to_file(out_dir.join("soncore_dsp.h"));

    println!("cargo:rerun-if-changed=src/lib.rs");
    println!("cargo:rerun-if-changed=src/decoder.rs");
    println!("cargo:rerun-if-changed=src/dsp.rs");
}
